package config

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"workout-assistant/internal/domain"
)

type Config struct {
	Env, Listen, Origin, DBPath, WebDir, BotToken string
	AdminID                                       int64
	Location                                      *time.Location
	InitDataAge, SessionTTL                       time.Duration
	DevBypass                                     bool
}

var (
	envKey   = regexp.MustCompile(`^[A-Z_][A-Z_0-9]*$`)
	botToken = regexp.MustCompile(`^[0-9]+:[a-zA-Z0-9_-]+$`)
)

func Load(path string) (Config, error) {
	values, err := readEnv(path)
	if err != nil {
		return Config{}, err
	}
	return parse(func(key, fallback string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		if value, ok := values[key]; ok {
			return value
		}
		return fallback
	})
}

func readEnv(path string) (map[string]string, error) {
	values := make(map[string]string)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	lines := bufio.NewScanner(file)
	for lineNo := 1; lines.Scan(); lineNo++ {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !envKey.MatchString(key) {
			return nil, fmt.Errorf("неверная строка .env (%d)", lineNo)
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "'") || strings.HasPrefix(value, `"`) {
			if len(value) < 2 || value[0] != value[len(value)-1] {
				return nil, fmt.Errorf("незакрытые кавычки в .env (%d)", lineNo)
			}
			value = value[1 : len(value)-1]
		}
		if _, exists := values[key]; exists {
			return nil, fmt.Errorf("поле %s повторяется в .env", key)
		}
		values[key] = value
	}
	return values, lines.Err()
}

func parse(get func(string, string) string) (Config, error) {
	cfg := Config{
		Env:      get("APP_ENV", "prod"),
		Listen:   get("LISTEN_ADDR", "127.0.0.1:8081"),
		Origin:   get("PUBLIC_ORIGIN", ""),
		DBPath:   get("DB_PATH", "./data/workout.db"),
		WebDir:   get("WEB_DIST_DIR", "./web/dist"),
		BotToken: get("TELEGRAM_BOT_TOKEN", ""),
	}
	if cfg.Env != "dev" && cfg.Env != "prod" {
		return Config{}, errors.New("APP_ENV должен быть prod или dev")
	}
	host, port, err := net.SplitHostPort(cfg.Listen)
	portNumber, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || portNumber == 0 {
		return Config{}, errors.New("LISTEN_ADDR должен содержать адрес и порт")
	}
	ip, _ := netip.ParseAddr(host)
	loopback := ip.IsLoopback() || host == "localhost"
	if cfg.Env == "prod" && !loopback {
		return Config{}, errors.New("для prod LISTEN_ADDR должен указывать на loopback")
	}
	bypass := get("DEV_BYPASS_AUTH", "false")
	if bypass != "true" && bypass != "false" {
		return Config{}, errors.New("DEV_BYPASS_AUTH должен быть true или false")
	}
	cfg.DevBypass = bypass == "true"
	if cfg.DevBypass && (cfg.Env != "dev" || !loopback || cfg.Origin != "") {
		return Config{}, errors.New("DEV_BYPASS_AUTH требует dev, loopback и пустой PUBLIC_ORIGIN")
	}
	if cfg.Origin != "" || cfg.Env == "prod" {
		origin, err := url.Parse(cfg.Origin)
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
			cfg.Origin != "https://"+origin.Host {
			return Config{}, errors.New("PUBLIC_ORIGIN должен быть HTTPS-адресом без пути")
		}
	}
	cfg.AdminID, err = strconv.ParseInt(get("TELEGRAM_USER_ID", ""), 10, 64)
	if err != nil || cfg.AdminID <= 0 {
		return Config{}, errors.New("TELEGRAM_USER_ID должен быть положительным целым")
	}
	if !botToken.MatchString(cfg.BotToken) || strings.Contains(cfg.BotToken, "REPLACE_ME") {
		return Config{}, errors.New("заполните TELEGRAM_BOT_TOKEN")
	}
	zone := get("TZ", "Europe/Moscow")
	cfg.Location, err = domain.LoadTimeZone(zone)
	if err != nil {
		return Config{}, errors.New("TZ должен быть часовым поясом IANA или смещением UTC, например UTC+3")
	}
	initAge, err := strconv.ParseInt(get("INIT_DATA_MAX_AGE_SECONDS", "86400"), 10, 32)
	if err != nil || initAge <= 0 {
		return Config{}, errors.New("INIT_DATA_MAX_AGE_SECONDS должен быть положительным целым")
	}
	days, err := strconv.Atoi(get("PWA_SESSION_TTL_DAYS", "90"))
	if err != nil || days < 1 || days > 365 {
		return Config{}, errors.New("PWA_SESSION_TTL_DAYS должен быть от 1 до 365")
	}
	if cfg.DBPath == "" || cfg.WebDir == "" {
		return Config{}, errors.New("DB_PATH и WEB_DIST_DIR должны содержать путь")
	}
	cfg.InitDataAge = time.Duration(initAge) * time.Second
	cfg.SessionTTL = time.Duration(days) * 24 * time.Hour
	return cfg, nil
}
