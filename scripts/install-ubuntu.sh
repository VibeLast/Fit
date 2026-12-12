#!/usr/bin/env bash
set -euo pipefail
umask 022

readonly service=workout-assistant
readonly root=/opt/workout-assistant
readonly env_file="$root/.env"
readonly unit="/etc/systemd/system/$service.service"
readonly caddyfile=/etc/caddy/Caddyfile
readonly site="/etc/caddy/sites/$service.caddy"
readonly source_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
readonly go_version=1.26.12 node_version=24.24.0
scratch=''

die() { printf '%s\n' "$*" >&2; exit 1; }

cleanup() {
    if [[ -n $scratch ]]; then
        rm -rf -- "$scratch"
    fi
}
trap cleanup EXIT

env_value() {
    local key=$1 fallback=${2-}
    awk -v key="$key" -v fallback="$fallback" '
        {
            sub(/^[[:space:]]+/, "")
            if (index($0, key "=") == 1) {
                if (++found > 1) exit 2
                value = substr($0, length(key) + 2)
                gsub(/^[[:space:]]+|[[:space:]]+$/, "", value)
                q = substr(value, 1, 1)
                if (q == "\"" || q == sprintf("%c", 39)) {
                    if (length(value) < 2 || substr(value, length(value), 1) != q) exit 2
                    value = substr(value, 2, length(value) - 2)
                }
            }
        }
        END { if (found <= 1) print found ? value : fallback }
    ' "$env_file"
}

valid_domain() {
    local domain=$1
    [[ ${#domain} -le 253 && $domain =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]]
}

listen_address() {
    local address
    address=$(env_value LISTEN_ADDR 127.0.0.1:8081) || die 'Проверьте LISTEN_ADDR в .env.'
    if [[ ! $address =~ ^(127(\.[0-9]{1,3}){3}|localhost|\[::1\]):([0-9]{1,5})$ ]]; then
        die 'LISTEN_ADDR должен содержать loopback-адрес и порт.'
    fi
    local port=${BASH_REMATCH[3]}
    (( 10#$port >= 1 && 10#$port <= 65535 )) || die 'Порт LISTEN_ADDR должен быть от 1 до 65535.'
    printf '%s\n' "$address"
}

check_origin() {
    local origin
    origin=$(env_value PUBLIC_ORIGIN) || die 'Проверьте PUBLIC_ORIGIN в .env.'
    [[ $origin == "https://$1" ]] || die 'PUBLIC_ORIGIN в .env должен совпадать с указанным HTTPS-доменом.'
}

install_packages() {
    local package
    local packages=()
    for package in caddy curl sqlite3 ca-certificates; do
        if [[ $(dpkg-query -W -f='${db:Status-Status}' "$package" 2>/dev/null || true) != installed ]]; then
            packages+=("$package")
        fi
    done
    if (( ${#packages[@]} )); then
        apt-get update
        apt-get install -y --no-install-recommends "${packages[@]}"
    fi
}

verified() {
    printf '%s  %s\n' "$1" "$2" | sha256sum --status --check
}

install_tool() {
    local name=$1 url=$2 checksum=$3 target=$4 binary=$5
    local archive="$root/.tools/$name"
    if ! [[ -f $archive ]] || ! verified "$checksum" "$archive"; then
        curl --proto '=https' -fsSL --retry 3 "$url" -o "$scratch/$name"
        verified "$checksum" "$scratch/$name" || die "Контрольная сумма $name не совпала."
        mv -fT -- "$scratch/$name" "$archive"
    fi
    if [[ ! -x $target/bin/$binary ]]; then
        [[ ! -e $target ]] || die "Неполная распаковка инструмента в $target."
        mkdir "$scratch/unpack"
        tar -xf "$archive" -C "$scratch/unpack" --strip-components=1 --no-same-owner
        mv -T -- "$scratch/unpack" "$target"
    fi
}

replace_file() {
    local mode=$1 input=$2 target=$3 temp
    temp=$(mktemp "$target.workout.XXXXXXXX") || return
    install -m "$mode" "$input" "$temp" || return
    if [[ -e $target ]]; then
        chown --reference="$target" "$temp" || return
    fi
    mv -fT -- "$temp" "$target"
}

configure_caddy() {
    local domain=$1 listen=$2
    install -d -m 0755 /etc/caddy/sites
    sed -e "s|__DOMAIN__|$domain|g" -e "s|__UPSTREAM__|$listen|g" "$source_dir/ops/$service.caddy" > "$scratch/site"
    if [[ -f $site ]] && grep -Fxq "$domain {" "$site" &&
        grep -Eq '^[[:space:]]*tls[[:space:]]+force_automate[[:space:]]*$' "$site"; then
        sed -i '1a\	tls force_automate' "$scratch/site"
    fi
    cp -p -- "$caddyfile" "$scratch/Caddyfile.old"
    cp -p -- "$caddyfile" "$scratch/Caddyfile.new"
    if [[ -f $site ]]; then
        cp -p -- "$site" "$scratch/site.old"
    fi
    if ! grep -Eq '^[[:space:]]*import[[:space:]]+"?(/etc/caddy/|\./)?sites/(\*\.caddy|\*|workout-assistant\.caddy)"?([[:space:]]|$)' "$caddyfile"; then
        printf '\nimport %s\n' "$site" >> "$scratch/Caddyfile.new"
    fi
    local caddy_mode
    caddy_mode=$(stat -c '%a' "$caddyfile")
    if ! replace_file 0644 "$scratch/site" "$site" ||
        { ! cmp -s "$scratch/Caddyfile.new" "$caddyfile" &&
            ! replace_file "$caddy_mode" "$scratch/Caddyfile.new" "$caddyfile"; } ||
        ! caddy validate --config "$caddyfile" --adapter caddyfile; then
        replace_file "$caddy_mode" "$scratch/Caddyfile.old" "$caddyfile"
        if [[ -f $scratch/site.old ]]; then
            replace_file 0644 "$scratch/site.old" "$site"
        else
            rm -f -- "$site"
        fi
        die 'Caddy отклонил конфигурацию. Предыдущий Caddyfile восстановлен.'
    fi
}

prepare() {
    local domain=$1
    valid_domain "$domain" || die 'Укажите DNS-имя в нижнем регистре, например gym.example.com.'
    [[ ! -L $env_file ]] || die 'Для .env требуется обычный файл в каталоге сервиса.'
    if [[ -e $env_file ]]; then check_origin "$domain"; fi
    install_packages
    if ! getent passwd "$service" >/dev/null; then
        useradd --system --user-group --home-dir "$root" --shell /usr/sbin/nologin "$service"
    fi
    install -d -m 0755 "$root" "$root/releases" "$root/.tools"
    install -d -m 0700 -o "$service" -g "$service" "$root/data"
    scratch=$(mktemp -d "$root/.prepare.XXXXXXXX")
    chmod 0711 "$scratch"

    if [[ ! -e $env_file && ! -L $env_file ]]; then
        sed "s|^PUBLIC_ORIGIN=.*$|PUBLIC_ORIGIN=https://$domain|" "$source_dir/.env.example" > "$scratch/env"
        chmod 0600 "$scratch/env"
        ln -- "$scratch/env" "$env_file"
    fi
    chmod 0600 "$env_file"
    local listen
    listen=$(listen_address)

    local node_arch go_sha node_sha
    case "$architecture" in
        amd64)
            node_arch=x64
            go_sha=625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f
            node_sha=e18f625c59096773a08eabc889e41a9b44a265478ca3ad36441b66f8216dde17
            ;;
        arm64)
            node_arch=arm64
            go_sha=f9d17b1a3568a74cf5ff519f43de64dd6b90460fb0fc875324b3df8aba991428
            node_sha=1d72b6c0f94bed300f455af7a57c373b1b899cf6768c51176b336a200db5de31
            ;;
    esac
    local go_file="go$go_version.linux-$architecture.tar.gz" go_dir="$root/.tools/go$go_version"
    local node_file="node-v$node_version-linux-$node_arch.tar.xz" node_dir="$root/.tools/node-v$node_version"
    install_tool "$go_file" "https://go.dev/dl/$go_file" "$go_sha" "$go_dir" go
    install_tool "$node_file" "https://nodejs.org/dist/v$node_version/$node_file" "$node_sha" "$node_dir" node
    [[ $("$go_dir/bin/go" version) == "go version go$go_version linux/$architecture" ]] || die 'Версия Go не совпала.'
    [[ $("$node_dir/bin/node" --version) == "v$node_version" ]] || die 'Версия Node.js не совпала.'

    local build="$scratch/build" release="$scratch/release" release_name
    release_name="$(date -u +%Y%m%dT%H%M%SZ)-$$"
    install -d -m 0700 "$build" "$build/web"
    cp -R -- "$source_dir/go.mod" "$source_dir/go.sum" "$source_dir/cmd" "$source_dir/internal" "$build/"
    cp -R -- "$source_dir/web/"{index.html,package.json,package-lock.json,tsconfig.json,vite.config.ts,src,public} "$build/web/"
    chown -R --no-dereference "$service:$service" "$build"
    runuser -u "$service" -- env -i \
        "PATH=$go_dir/bin:$node_dir/bin:/usr/bin:/bin" GOTOOLCHAIN=local CGO_ENABLED=0 \
        "GOPATH=$build/.cache/gopath" "GOCACHE=$build/.cache/go-build" "XDG_CONFIG_HOME=$build/.cache/config" \
        "npm_config_cache=$build/.cache/npm" "npm_config_userconfig=$build/.npmrc" \
        bash -euc '
            cd "$1"
            go build -mod=readonly -trimpath -buildvcs=false -o workout-assistant ./cmd/server
            cd web
            npm ci --no-audit --no-fund
            npm run build
        ' bash "$build"

    install -d -m 0755 "$release/web"
    install -m 0755 "$build/workout-assistant" "$release/workout-assistant"
    cp -R -- "$build/web/dist" "$release/web/"
    ln -s "$root/data" "$release/data"
    configure_caddy "$domain" "$listen"
    replace_file 0644 "$source_dir/ops/$service.service" "$unit"
    systemctl daemon-reload
    mv -T -- "$release" "$root/releases/$release_name"
    ln -s "releases/$release_name" "$scratch/current"
    mv -fT -- "$scratch/current" "$root/current"
    printf 'Релиз подготовлен. Заполните Telegram-параметры в %s и выполните start.\n' "$env_file"
}

wait_health() {
    local url=$1 count=$2 i result
    for ((i = 0; i < count; i++)); do
        if result=$(curl --silent --show-error --output /dev/null --write-out 'HTTP %{http_code}' --max-time 4 "$url" 2>&1) &&
            [[ $result == 'HTTP 200' ]]; then
            return 0
        fi
        sleep 2
    done
    die "Нет ответа 200 от $url ($result).
Журнал можно посмотреть командой journalctl -u $service -u caddy -n 80 --no-pager -l."
}

start() {
    [[ ! -L $env_file ]] || die 'Для .env требуется обычный файл в каталоге сервиса.'
    [[ -f $env_file && -x $root/current/workout-assistant && -f $unit && -f $site ]] || die 'Сначала выполните prepare <ДОМЕН>.'
    local mode bypass origin domain token id listen
    mode=$(env_value APP_ENV) || die 'Проверьте APP_ENV в .env.'
    bypass=$(env_value DEV_BYPASS_AUTH) || die 'Проверьте DEV_BYPASS_AUTH в .env.'
    [[ $mode == prod && $bypass == false ]] || die 'Нужны APP_ENV=prod и DEV_BYPASS_AUTH=false.'
    origin=$(env_value PUBLIC_ORIGIN) || die 'Проверьте PUBLIC_ORIGIN в .env.'
    domain=${origin#https://}
    valid_domain "$domain" && [[ $origin == "https://$domain" ]] || die 'Проверьте HTTPS-адрес PUBLIC_ORIGIN.'
    token=$(env_value TELEGRAM_BOT_TOKEN) || die 'Проверьте TELEGRAM_BOT_TOKEN в .env.'
    id=$(env_value TELEGRAM_USER_ID) || die 'Проверьте TELEGRAM_USER_ID в .env.'
    [[ $token =~ ^[0-9]+:[a-zA-Z0-9_-]+$ && $token != *REPLACE_ME* ]] || die 'Заполните TELEGRAM_BOT_TOKEN в .env.'
    [[ $id =~ ^[1-9][0-9]{0,18}$ ]] || die 'Заполните положительный TELEGRAM_USER_ID в .env.'
    if [[ ${#id} == 19 && $id > 9223372036854775807 ]]; then die 'TELEGRAM_USER_ID вне диапазона int64.'; fi
    unset token id
    listen=$(listen_address)
    if ! grep -Fxq "$domain {" "$site" || ! grep -Fq "reverse_proxy $listen {" "$site"; then
        die 'Параметры .env изменились. Повторите prepare с текущим доменом.'
    fi
    chmod 0600 "$env_file"
    caddy validate --config "$caddyfile" --adapter caddyfile
    systemctl enable "$service" caddy
    systemctl restart "$service"
    systemctl reload-or-restart caddy
    wait_health "http://$listen/healthz" 15
    wait_health "$origin/healthz" 40
    printf 'Сервис доступен по адресу %s\n' "$origin"
    printf 'Логи: journalctl -u %s -f\n' "$service"
    printf 'Резервная копия: sqlite3 %s/data/workout.db ".backup '\''%s/data/backup.db'\''"\n' "$root" "$root"
}

case "${1-}" in
    prepare) [[ $# == 2 ]] || die 'Формат: prepare <ДОМЕН>.' ;;
    start) [[ $# == 1 ]] || die 'Формат: start.' ;;
    *) die 'Формат: prepare <ДОМЕН> или start.' ;;
esac
[[ $EUID -eq 0 ]] || die 'Запустите установщик через sudo.'
. /etc/os-release
[[ $ID == ubuntu ]] || die 'Установщик предназначен для Ubuntu.'
architecture=$(dpkg --print-architecture)
[[ $architecture == amd64 || $architecture == arm64 ]] || die 'Поддерживаются Ubuntu amd64 и arm64.'
exec 9>/run/lock/workout-assistant.lock
flock -n 9 || die 'Установщик уже запущен.'

"$@"
