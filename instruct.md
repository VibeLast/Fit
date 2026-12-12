# Инструкция по созданию сервиса «Помощник по тренировкам» (Workout Assistant)

Документ — полное техническое задание и архитектурная спецификация для реализации сервиса с нуля в директории `/home/vulast/Документы/Tren_Zal`.

> **Принцип реализации:** минимально достаточный, чистый и надёжный код без оверинжиниринга. Никаких микросервисов, Redis, брокеров очередей, ORM, внешних UI/chart-фреймворков. Один Go-бинарник обслуживает HTTP API, раздаёт статику Telegram Mini App / PWA и ведёт Telegram-бота; данные хранятся в одном файле SQLite с жёсткой изоляцией по `user_id`, а клиент работает по принципу **Offline-First** через `IndexedDB` + `Service Worker`.

---

## 1. Назначение и границы (Scope)

Сервис помогает планировать силовые тренировки по дням-шаблонам сплита, отмечать подходы одной рукой прямо в зале (в том числе при полном отсутствии мобильной сети) и отслеживать историю и статистику прогресса. Доступ закрытый — для владельца-администратора и добавленных им пользователей Telegram.

### Входит в MVP

- **Два канала запуска из единой фронтенд-сборки:**
  1. **Telegram Mini App (TMA)** — мгновенное открытие из кнопки меню или сообщения Telegram-бота без установки и паролей.
  2. **Устанавливаемая офлайн-PWA** — ярлык на домашнем экране телефона (`manifest.webmanifest` + `Service Worker`), открывается даже в авиарежиме в подвальном зале; вход один раз по одноразовому 6-значному коду из команды `/pwa` в боте.
- **Закрытый многопользовательский доступ с управлением через бота:**
  - Главный администратор задаётся в `.env` через `TELEGRAM_USER_ID` (всегда имеет доступ).
  - Администратор управляет списком допущенных пользователей в личном чате с ботом (`/allow <id> [имя]`, `/revoke <id>`, `/users`).
  - У каждого пользователя полностью изолированы справочник упражнений, шаблоны дней, активная и прошлые тренировки, замеры веса тела и PWA-сессии.
- **Единый личный справочник упражнений и дни-шаблоны сплита:**
  - Пользователь создаёт упражнения сам с нуля (без мусорных предзаполненных баз). Одно упражнение из справочника может входить в несколько дней сплита и ведёт единую историю и статистику.
  - Именованные дни-шаблоны сплита (например, «День А — Грудь / Руки», «День Б — Спина», «Ноги») без жёсткой привязки к дням недели: порядок дней и порядок упражнений внутри дня настраиваются.
- **Проведение активной тренировки (Offline-First):**
  - У каждого упражнения в тренировке **1-й подход автоматически создаётся разминочным**, остальные — рабочими (количество рабочих подходов берётся из шаблона дня).
  - Автоподстановка весов и повторов с прошлой завершённой тренировки по этому упражнению (отдельно для разминочного и по номерам рабочих подходов) + подпись ориентира «Прошлый раз».
  - Отметка подхода галочкой `✓` с мгновенным сохранением в `IndexedDB` (`0 мс`), тактильным откликом (`HapticFeedback` / `navigator.vibrate`) и автоматическим запуском **таймера отдыха** (`-15с`, `+30с`, `Пропустить`).
  - Удержание экрана включённым во время активной тренировки через `Screen Wake Lock API`.
  - **Изменение тренировки на лету:** добавление/удаление подходов, добавление новых или существующих упражнений, удаление и перестановка упражнений прямо в процессе. При завершении изменённой тренировки — опциональный переключатель «Обновить шаблон дня этими изменениями» (по умолчанию выключен).
- **История и статистика прогресса:**
  - **Тоннаж (`Σ вес × повторы`)** считается по **всем выполненным подходам вместе с разминочным**.
  - **Максимальный рабочий вес, расчётный 1ПМ (Эпли) и личные рекорды (`PR`)** считаются **только по выполненным рабочим подходам** (разминка их не искажает).
  - Лёгкие SVG-графики по каждому упражнению: рабочий вес, тоннаж за тренировку, расчётный 1ПМ + плашки рекордов (`PR`).
  - Лента / календарь прошлых тренировок с просмотром деталей, редактированием весов/повторов/подходов и удалением записи.
  - Общая сводка: количество тренировок за текущую неделю и за 30 дней, серия недель без пропусков (`streak`) и суммарный тоннаж.
  - Журнал и SVG-график собственного веса тела.

### Вне рамок MVP (НЕ реализовывать)

- Предзаполненные каталоги упражнений с картинками/видео.
- Несиловые типы упражнений (таймеры планки, GPS/дистанция кардио) и текстовые заметки к подходам.
- Автоматические напоминания, утренние рассылки и спам-сводки от Telegram-бота.
- Публичная регистрация, пароли, OAuth сторонних провайдеров и социальные функции (ленты друзей, шаринг).

---

## 2. Технологический стек

| Компонент | Технология | Комментарий |
|---|---|---|
| **Backend + Bot** | Go (`1.26+`, stdlib `net/http` `ServeMux`, `encoding/json`, `log/slog`, `crypto/rand`, `crypto/hmac`) | Без веб-фреймворков. Graceful shutdown через `signal.NotifyContext`. Обязательно `import _ "time/tzdata"`. |
| **Telegram Bot API** | `github.com/go-telegram/bot` | Long polling, идиоматичный `context.Context`. Только личные сообщения (`chat.type == "private"`). |
| **База данных сервера** | SQLite — `modernc.org/sqlite` (pure-Go, без CGO) | Один файл `data/workout.db` в режиме `WAL`. Весь SQL изолирован в `internal/store`. |
| **Frontend (TMA + PWA)** | Vue 3.5 + TypeScript (`strict: true`) + Vite + `vite-plugin-pwa` | Чистая SPA без Astro. Service Worker кэширует app shell (`index.html`, JS, CSS, иконки) для холодного старта без сети. |
| **Клиентское хранилище** | Нативный `IndexedDB` (небольшая типизированная обёртка без тяжёлых зависимостей) | Изолированная БД `workout-db-<userId>` в браузере: снапшот данных, активная тренировка и `outbox`-очередь синхронизации. |
| **Графики** | Собственные Vue SVG-компоненты | Линейный/столбчатый график на чистом `<svg>` без Chart.js / ECharts. |
| **Reverse proxy & HTTPS** | Caddy + `systemd` на Ubuntu VPS | HTTPS обязателен для Telegram Mini App, Service Worker, `WakeLock` и префикса cookie `__Host-`. |

---

## 3. Структура проекта

```text
Tren_Zal/
├── cmd/
│   └── server/
│       └── main.go                 # Точка входа, DI, миграции, запуск HTTP + бота, graceful shutdown
├── internal/
│   ├── config/
│   │   ├── config.go               # Чтение и строгая валидация env / .env
│   │   └── config_test.go
│   ├── domain/
│   │   ├── stats.go                # Чистая математика: тоннаж (с разминкой), 1ПМ, рабочий вес, PR, streak
│   │   ├── autofill.go             # Правила автоподстановки весов/повторов из прошлой тренировки
│   │   └── stats_test.go           # Юнит-тесты формул и краевых случаев
│   ├── auth/
│   │   ├── telegram.go             # Проверка Telegram initData (HMAC-SHA256, auth_date)
│   │   ├── session.go              # Генерация/хеширование токенов PWA-сессии, CSRF и 6-значных кодов
│   │   ├── ratelimit.go            # In-memory ограничитель попыток ввода кода /pwa (429 Retry-After)
│   │   └── auth_test.go            # Тесты initData, cookie-сессий, CSRF, истечения кодов и rate limit
│   ├── store/
│   │   ├── sqlite.go               # Открытие БД, PRAGMA WAL/foreign_keys/busy_timeout, миграции
│   │   ├── migrations/
│   │   │   └── 001_init.sql        # Полная начальная схема SQLite
│   │   ├── users.go                # allowed_users, pwa_sessions, pwa_login_codes, отзыв доступа
│   │   ├── catalog.go              # Справочник упражнений и дни-шаблоны сплита
│   │   ├── workouts.go             # Запись/редактирование/удаление тренировок, история
│   │   ├── bodyweight.go           # Журнал замеров веса тела
│   │   ├── sync.go                 # Идемпотентное применение батча outbox-операций по (user_id, op_id)
│   │   └── sqlite_test.go          # Тесты хранилища, изоляции user_id и идемпотентности
│   ├── httpapi/
│   │   ├── server.go               # ServeMux, middleware (auth TMA/Cookie, CSRF, CrossOriginProtection, limits)
│   │   ├── handlers_auth.go        # POST /api/auth/pwa-login, POST /api/auth/logout, GET /api/auth/me
│   │   ├── handlers_state.go       # GET /api/state, POST /api/sync, PATCH /api/settings
│   │   ├── handlers_catalog.go     # CRUD упражнений и дней-шаблонов
│   │   ├── handlers_workouts.go    # CRUD завершённых тренировок и замеров веса тела
│   │   ├── dto.go                  # Строгие DTO, валидация полей, единый формат ошибок
│   │   └── server_test.go          # Интеграционные тесты HTTP API (httptest)
│   └── bot/
│       ├── bot.go                  # /start, /pwa, админские /allow, /revoke, /users
│       └── bot_test.go             # Тесты прав админа, whitelist, фильтра личного чата
├── web/
│   ├── index.html                  # Подключение telegram-web-app.js (неблокирующее для офлайна), viewport-fit=cover
│   ├── public/
│   │   └── icons/                  # Иконки PWA (192x192, 512x512, maskable)
│   ├── package.json
│   ├── package-lock.json
│   ├── tsconfig.json
│   ├── vite.config.ts              # Vite + @vitejs/plugin-vue + vite-plugin-pwa + dev proxy
│   └── src/
│       ├── main.ts
│       ├── App.vue                 # Shell 100dvh, нижняя навигация, баннер активной тренировки / таймера
│       ├── telegram.d.ts
│       ├── api/
│       │   ├── client.ts           # Fetch с поддержкой TMA header и Cookie + X-CSRF-Token
│       │   └── guards.ts           # Runtime-проверка JSON от unknown (без слепых as DTO)
│       ├── offline/
│       │   ├── db.ts               # IndexedDB (snapshot, activeWorkout, outbox) с ключом userId
│       │   ├── sync.ts             # Очередь операций, отправка POST /api/sync при online/visibilitychange
│       │   └── wakelock.ts         # Управление navigator.wakeLock во время активной тренировки
│       ├── domain/
│       │   └── calc.ts             # Клиентский расчёт тоннажа, 1ПМ, PR и автоподстановки в офлайне
│       ├── components/
│       │   ├── PwaLoginScreen.vue  # Экран ввода 6-значного кода /pwa при первом запуске вне Telegram
│       │   ├── DaysTab.vue         # Список дней-шаблонов, быстрый старт тренировки, редактор шаблона
│       │   ├── ActiveWorkout.vue   # Экран тренировки: карточки упражнений, разминка + рабочие, галочки ✓
│       │   ├── RestTimerBar.vue    # Плавающий таймер отдыха (на основе endsAtMs) с -15с / +30с / Сброс
│       │   ├── HistoryTab.vue      # Лента/календарь тренировок, просмотр и редактирование прошлой записи
│       │   ├── StatsTab.vue        # Сводка (неделя/месяц/streak/тоннаж), SVG-графики упражнений и веса тела
│       │   ├── ExercisePicker.vue  # Выбор из личного справочника + создание нового упражнения на месте
│       │   ├── SvgTrendChart.vue   # Универсальный лёгкий SVG-график с точками и подписями экстремумов
│       │   └── DialogSheet.vue     # Нативный <dialog> с корректным закрытием и фокусом
│       └── styles/
│           └── main.css            # Мобильный UI под --tg-theme-* с чистыми светлой/тёмной темами для PWA
├── ops/
│   ├── workout-assistant.service   # Шаблон systemd
│   └── workout-assistant.caddy     # Шаблон Caddy
├── scripts/
│   └── install-ubuntu.sh           # Повторяемый установщик: prepare <ДОМЕН> и start
├── .env.example
├── .gitignore
├── go.mod
├── go.sum
├── instruct.md
├── DEPLOY.md
└── README.md
```

---

## 4. Конфигурация (`.env`)

Все секреты и параметры запуска читаются из переменных окружения и файла `.env` (исключён из Git, права на сервере `0600`). Переменные окружения процесса имеют приоритет над `.env`.

```dotenv
# Окружение: prod или dev (по умолчанию prod)
APP_ENV=prod

# Адрес прослушивания Go-сервера (за Caddy — строго loopback)
LISTEN_ADDR=127.0.0.1:8081

# Публичный HTTPS-адрес сервиса без завершающего /. Обязателен в prod.
PUBLIC_ORIGIN=https://gym.example.com

# Путь к файлу SQLite (родительский каталог создаётся автоматически с 0700)
DB_PATH=./data/workout.db

# Путь к собранной статике фронта
WEB_DIST_DIR=./web/dist

# Токен Telegram-бота и числовой Telegram ID главного администратора (обязательны)
TELEGRAM_BOT_TOKEN=123456:REPLACE_ME
TELEGRAM_USER_ID=REPLACE_ME

# Часовой пояс по умолчанию для календарных недель, дат веса тела и сводок
TZ=Europe/Moscow

# Максимальный возраст Telegram initData в секундах (по умолчанию 86400 = 24 часа)
INIT_DATA_MAX_AGE_SECONDS=86400

# Срок жизни PWA cookie-сессии в днях (по умолчанию 90, диапазон 1..365)
PWA_SESSION_TTL_DAYS=90

# Только для локальной отладки: допустимо ТОЛЬКО при APP_ENV=dev, loopback LISTEN_ADDR и пустом PUBLIC_ORIGIN
DEV_BYPASS_AUTH=false
```

**Правила валидации на старте:**
- `TELEGRAM_USER_ID` должен быть положительным `int64`.
- `TZ` должен успешно загружаться через `time.LoadLocation`.
- В `APP_ENV=prod` обязательно задан `https://` `PUBLIC_ORIGIN` без пути и слэша на конце, а `DEV_BYPASS_AUTH` обязан быть `false` (иначе фатальная ошибка конфигурации до открытия сокета).

---

## 5. База данных (SQLite)

### 5.1. Подключение и настройки (`modernc.org/sqlite`)

- DSN формируется через `url.URL` с параметрами:
  `_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)`.
- Настройка пула `database/sql`:
  ```go
  db.SetMaxOpenConns(1)
  db.SetMaxIdleConns(1)
  ```
  Один пул сериализует пишущие и читающие транзакции внутри Go-процесса без гонок `SQLITE_BUSY`.
- Автоматические миграции при старте через таблицу `schema_migrations (version INTEGER PRIMARY KEY)`.
- После применения миграций сервер автоматически гарантирует наличие строки главного администратора (`TELEGRAM_USER_ID`) в `allowed_users` (`is_admin = 1`).

### 5.2. Идентификаторы и схема (`001_init.sql`)

Для совместимости с **Offline-First** предметные сущности, которые могут создаваться на телефоне без интернета (`exercises`, `day_templates`, `workouts`, `body_weight_logs`), используют строковые **UUIDv4** в нижнем регистре (`id TEXT PRIMARY KEY`, формат `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`). Это позволяет создавать тренировку и новое упражнение в полном офлайне и сразу ссылаться на них без ожидания серверного `AUTOINCREMENT`.

```sql
-- Список допущенных пользователей Telegram (управляется админом через бота)
CREATE TABLE IF NOT EXISTS allowed_users (
    user_id     INTEGER PRIMARY KEY,               -- Telegram user ID (положительный int64)
    label       TEXT    NOT NULL DEFAULT '',       -- Необязательная пометка админа (имя)
    is_admin    INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    added_by    INTEGER NOT NULL,
    created_at  TEXT    NOT NULL                   -- UTC RFC3339
);

-- Настройки конкретного пользователя
CREATE TABLE IF NOT EXISTS user_settings (
    user_id           INTEGER PRIMARY KEY,
    rest_seconds      INTEGER NOT NULL DEFAULT 90 CHECK (rest_seconds >= 15 AND rest_seconds <= 600),
    time_zone         TEXT    NOT NULL DEFAULT 'Europe/Moscow',
    updated_at        TEXT    NOT NULL
);

-- Одноразовые 6-значные коды входа в PWA (команда /pwa в боте)
CREATE TABLE IF NOT EXISTS pwa_login_codes (
    user_id         INTEGER PRIMARY KEY,           -- Не более одного активного кода на пользователя
    code_hash       BLOB    NOT NULL,              -- SHA-256 от 6-значного кода
    failed_attempts INTEGER NOT NULL DEFAULT 0,
    expires_at      TEXT    NOT NULL,              -- UTC RFC3339 (now + 5 минут)
    created_at      TEXT    NOT NULL
);

-- Сессии установленных PWA (вне Telegram)
CREATE TABLE IF NOT EXISTS pwa_sessions (
    id           TEXT    PRIMARY KEY,              -- UUID сессии
    user_id      INTEGER NOT NULL,
    token_hash   BLOB    NOT NULL UNIQUE,          -- SHA-256 от opaque cookie token
    csrf_token   TEXT    NOT NULL,                 -- Случайный токен (32 байта base64url) для X-CSRF-Token
    user_agent   TEXT    NOT NULL DEFAULT '',
    expires_at   TEXT    NOT NULL,
    last_seen_at TEXT    NOT NULL,
    created_at   TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pwa_sessions_user ON pwa_sessions (user_id);

-- Единый личный справочник упражнений пользователя
CREATE TABLE IF NOT EXISTS exercises (
    id          TEXT    PRIMARY KEY,               -- UUIDv4
    user_id     INTEGER NOT NULL,
    name        TEXT    NOT NULL,
    name_key    TEXT    NOT NULL,                  -- lower(trim(name))
    is_archived INTEGER NOT NULL DEFAULT 0 CHECK (is_archived IN (0, 1)),
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL,
    UNIQUE (user_id, name_key)
);
CREATE INDEX IF NOT EXISTS idx_exercises_user ON exercises (user_id, is_archived, name);

-- Именованные дни-шаблоны сплита
CREATE TABLE IF NOT EXISTS day_templates (
    id         TEXT    PRIMARY KEY,                -- UUIDv4
    user_id    INTEGER NOT NULL,
    name       TEXT    NOT NULL,                   -- Например, «День А — Грудь / Руки»
    position   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_day_templates_user ON day_templates (user_id, position);

-- Состав дня-шаблона (порядок упражнений и число рабочих подходов; +1 разминочный добавляется автоматически)
CREATE TABLE IF NOT EXISTS day_template_items (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id        TEXT    NOT NULL REFERENCES day_templates(id) ON DELETE CASCADE,
    user_id            INTEGER NOT NULL,
    exercise_id        TEXT    NOT NULL REFERENCES exercises(id) ON DELETE RESTRICT,
    position           INTEGER NOT NULL,
    working_sets_count INTEGER NOT NULL DEFAULT 3 CHECK (working_sets_count >= 1 AND working_sets_count <= 20),
    target_reps        INTEGER NOT NULL DEFAULT 10 CHECK (target_reps >= 1 AND target_reps <= 200)
);
CREATE INDEX IF NOT EXISTS idx_day_template_items_tpl ON day_template_items (template_id, position);

-- Тренировки (завершённые и черновик текущей активной тренировки)
CREATE TABLE IF NOT EXISTS workouts (
    id               TEXT    PRIMARY KEY,          -- UUIDv4
    user_id          INTEGER NOT NULL,
    template_id      TEXT    REFERENCES day_templates(id) ON DELETE SET NULL,
    title_snapshot   TEXT    NOT NULL,             -- Название дня на момент тренировки
    status           TEXT    NOT NULL CHECK (status IN ('active', 'completed')),
    workout_date     TEXT    NOT NULL,             -- Локальная дата старта YYYY-MM-DD в TZ пользователя
    started_at       TEXT    NOT NULL,             -- UTC RFC3339
    finished_at      TEXT,                         -- UTC RFC3339 (NULL пока active)
    updated_at       TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_workouts_user_status_date ON workouts (user_id, status, workout_date DESC, started_at DESC);

-- Упражнения внутри конкретной тренировки
CREATE TABLE IF NOT EXISTS workout_exercises (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    workout_id    TEXT    NOT NULL REFERENCES workouts(id) ON DELETE CASCADE,
    user_id       INTEGER NOT NULL,
    exercise_id   TEXT    NOT NULL REFERENCES exercises(id) ON DELETE RESTRICT,
    position      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_workout_exercises_w ON workout_exercises (workout_id, position);

-- Подходы внутри упражнения тренировки
CREATE TABLE IF NOT EXISTS workout_sets (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    workout_exercise_id INTEGER NOT NULL REFERENCES workout_exercises(id) ON DELETE CASCADE,
    position            INTEGER NOT NULL,          -- 0 = разминочный подход в начале, 1..N = рабочие
    is_warmup           INTEGER NOT NULL DEFAULT 0 CHECK (is_warmup IN (0, 1)),
    weight_kg           REAL    NOT NULL DEFAULT 0 CHECK (weight_kg >= 0 AND weight_kg <= 2000),
    reps                INTEGER NOT NULL DEFAULT 0 CHECK (reps >= 0 AND reps <= 1000),
    completed           INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    completed_at        TEXT                       -- UTC RFC3339 (когда нажата галочка ✓)
);
CREATE INDEX IF NOT EXISTS idx_workout_sets_we ON workout_sets (workout_exercise_id, position);

-- Замеры собственного веса тела (один актуальный замер на календарную дату)
CREATE TABLE IF NOT EXISTS body_weight_logs (
    id            TEXT    PRIMARY KEY,             -- UUIDv4
    user_id       INTEGER NOT NULL,
    measured_date TEXT    NOT NULL,                -- YYYY-MM-DD
    weight_kg     REAL    NOT NULL CHECK (weight_kg >= 20 AND weight_kg <= 400),
    updated_at    TEXT    NOT NULL,
    UNIQUE (user_id, measured_date)
);
CREATE INDEX IF NOT EXISTS idx_body_weight_user_date ON body_weight_logs (user_id, measured_date DESC);

-- Журнал применённых идемпотентных офлайн-операций клиента
CREATE TABLE IF NOT EXISTS sync_operations (
    user_id    INTEGER NOT NULL,
    op_id      TEXT    NOT NULL,                   -- UUIDv4 операции из клиентского outbox
    op_type    TEXT    NOT NULL,
    applied_at TEXT    NOT NULL,
    PRIMARY KEY (user_id, op_id)
);
```

> **Почему `allowed_users` не имеет `ON DELETE CASCADE` на `workouts` и `exercises`:** если админ случайно выполнит `/revoke <id>`, доступ пользователя и его активные сессии закрываются мгновенно, но накопленная история тренировок не уничтожается безвозвратно. При повторном `/allow <id>` история снова доступна владельцу аккаунта.

---

## 6. Бизнес-логика и математика (соблюсти точно)

### 6.1. Единый справочник упражнений

- Название очищается через `strings.TrimSpace(name)` (от 1 до 100 Unicode-символов), ключ уникальности `name_key = strings.ToLower(trimmedName)` уникален в рамках `user_id` (конфликт → `409`).
- Удаление упражнения:
  - Если упражнение ещё ни разу не использовалось в `workouts` и `day_template_items` — физический `DELETE`.
  - Если упражнение уже есть в прошлых тренировках — переводить в архив (`is_archived = 1`) вместо удаления, чтобы графики и история прошлых тренировок никогда не теряли названия.

### 6.2. Разминочный подход и автоподстановка при старте тренировки

При старте новой тренировки по шаблону дня `day_template`:
1. Для каждого упражнения шаблона создаётся **ровно 1 разминочный подход в начале** (`position = 0`, `is_warmup = 1`) и `working_sets_count` рабочих подходов (`position = 1..N`, `is_warmup = 0`). Все подходы создаются с `completed = 0`.
2. **Автоподстановка значений (`weight_kg`, `reps`):**
   Ищется самая свежая завершённая тренировка (`status = 'completed'`) данного `user_id`, в которой есть хотя бы один выполненный подход (`completed = 1`) этого `exercise_id` (независимо от того, в каком дне сплита она была):
   - Для **разминочного подхода**: если в той прошлой тренировке был выполнен разминочный подход (`is_warmup = 1, completed = 1`), подставить его `weight_kg` и `reps`; иначе `weight_kg = 0`, `reps = target_reps` из шаблона (по умолчанию `10`).
   - Для **$k$-го рабочего подхода** ($k = 1 \dots N$): взять $k$-й выполненный рабочий подход из той прошлой тренировки; если в прошлый раз рабочих подходов было меньше $k$, взять значения последнего выполненного рабочего подхода той тренировки; если упражнение выполняется впервые — `weight_kg = 0`, `reps = target_reps`.
   - В UI рядом с каждым подходом показывать подсказку «Прошлый: `60 × 10`» (или `—`, если впервые).

### 6.3. Ход тренировки, таймер отдыха и изменения на лету

- У пользователя может быть не более одной активной тренировки (`status = 'active'`). Если активная тренировка уже есть, вкладка тренировок сразу предлагает продолжить её.
- Чтобы отметить подход галочкой `✓` (`completed = 1`), поле `reps` должно быть целым числом `>= 1`, `weight_kg >= 0` (0 допустим для подходов с собственным весом или пустым движением). При снятии галочки `completed = 0`, `completed_at = null`.
- **Автоматический таймер отдыха:**
  - В момент перевода любого подхода из `completed = 0` в `completed = 1` запускается (или перезапускается заново) таймер отдыха на `user_settings.rest_seconds` (по умолчанию `90` сек).
  - Таймер хранит абсолютную метку окончания `endsAtMs = Date.now() + restSeconds * 1000`. Оставшееся время вычисляется как `ceil((endsAtMs - Date.now()) / 1000)` — благодаря этому блокировка экрана телефона или сворачивание приложения не сбивают отсчёт.
  - Кнопки управления таймером: `-15с`, `+30с` (сдвигают `endsAtMs`), `Пропустить` (скрывает таймер). При достижении `0` — виброотклик и визуальная подсветка «Отдых окончен».
- **Изменение тренировки на лету:**
  - Пользователь может в любой момент активной тренировки:
    - добавить или удалить рабочий подход в упражнении;
    - добавить новое или существующее упражнение из личного справочника (оно также получает 1 разминочный подход в начале + 3 рабочих с автоподстановкой);
    - удалить упражнение из текущей тренировки или поменять порядок упражнений.
  - Если состав упражнений или количество рабочих подходов отличается от исходного `day_template`, в диалоге «Завершить тренировку» показывается чекбокс **«Сохранить изменения в шаблон дня»** (по умолчанию **снят**, чтобы разовая замена занятого тренажёра в зале не ломала базовую программу). Если пользователь отметил чекбокс — `day_template_items` обновляется по составу завершаемой тренировки.
- **Завершение тренировки:**
  - В итоговую завершённую тренировку (`status = 'completed'`) сохраняются **только отмеченные галочкой подходы (`completed = 1`)**. Неотмеченные строки отбрасываются (если есть неотмеченные подходы, в диалоге завершения выводится предупреждение: «Неотмеченные подходы (N) не будут записаны»).
  - Нельзя завершить тренировку с `0` выполненных подходов — такую тренировку можно либо продолжить, либо отменить («Удалить черновик»).

### 6.4. Математика статистики прогресса

Все показатели истории строятся строго по завершённым тренировкам (`status = 'completed'`) и выполненным подходам (`completed = 1`).

1. **Тоннаж (`tonnageKg`) — ВМЕСТЕ с разминочным подходом:**
   - Тоннаж подхода (включая `is_warmup = 1` и `is_warmup = 0`):
     $$\text{setTonnage} = \text{weightKg} \times \text{reps}$$
   - Тоннаж упражнения за тренировку = сумма `setTonnage` по всем выполненным подходам этого упражнения (разминочный + рабочие).
   - Тоннаж всей тренировки / недели / месяца = сумма `setTonnage` по всем выполненным подходам за соответствующий период.
2. **Максимальный рабочий вес (`maxWorkingWeightKg`) — ТОЛЬКО по рабочим подходам (`is_warmup = 0`):**
   - Максимум `weightKg` среди подходов с `completed = 1` и `is_warmup = 0`. Если в упражнении выполнен только разминочный подход, точка рабочего веса и 1ПМ для графика не формируется (`null`).
3. **Расчётный одноповторный максимум (`estimated1RMKg`, формула Эпли) — ТОЛЬКО по рабочим подходам (`is_warmup = 0`):**
   - Для каждого рабочего подхода (`is_warmup = 0, completed = 1`):
     - если `weightKg == 0` → `0`;
     - если `reps == 1` → `weightKg`;
     - если `reps > 1` → $\text{weightKg} \times \left(1 + \frac{\text{reps}}{30.0}\right)$.
   - Значение 1ПМ упражнения за тренировку = максимум расчётного 1ПМ среди рабочих подходов этой тренировки. Округление до `0.1` применяется только при форматировании в UI.
4. **Личные рекорды (`PR`) по упражнению — ТОЛЬКО по рабочим подходам (`is_warmup = 0` и `weightKg > 0`):**
   - `bestWeightPR`: исторический максимум `weightKg` (и сколько повторов было сделано с этим весом).
   - `best1RMPR`: исторический максимум расчётного 1ПМ.
5. **Общая сводка активности и серия (`streakWeeks`):**
   - Календарные недели определяются по ISO-8601 (понедельник — воскресенье) относительно `workout_date` (`YYYY-MM-DD` в `time_zone` пользователя).
   - `workoutsThisWeek`: число завершённых тренировок с понедельника текущей недели.
   - `workoutsLast30Days` и `tonnageLast30Days`: за последние 30 календарных дней включительно (`today - 29 days .. today`).
   - `streakWeeks`: число подряд идущих календарных недель с `>= 1` завершённой тренировкой. Если на текущей неделе тренировка уже была, отсчёт идёт от текущей недели назад; если на текущей неделе тренировки ещё не было (например, сегодня понедельник, а тренировка завтра), серия не обнуляется преждевременно и считается от прошлой завершённой недели назад.

---

## 7. Аутентификация, управление доступом и безопасность

### 7.1. Модель доступа и команды Telegram-бота (`internal/bot`)

Бот отвечает **только в личном чате (`chat.type == "private"`)**. Любые сообщения из групп/каналов игнорируются. При обращении неавторизованного `user_id` бот ничего не раскрывает и пишет в лог только факт отказа и числовой `user_id` (без текста сообщения и без секретов).

| Команда | Кто может вызвать | Действие |
|---|---|---|
| `/start` | Любой пользователь из `allowed_users` (включая `TELEGRAM_USER_ID`) | Отправляет приветствие с `InlineKeyboardButton.web_app` («Открыть тренировки» → `PUBLIC_ORIGIN`) и вызывает `setChatMenuButton` для этого чата. |
| `/pwa` | Любой пользователь из `allowed_users` | Генерирует через `crypto/rand` одноразовый 6-значный цифровой код (`000000`–`999999`), сохраняет в `pwa_login_codes` только `SHA-256(code)` со сроком `now + 5 минут` (перезаписывая предыдущий код этого пользователя) и отправляет код в чат с краткой инструкцией входа в PWA. |
| `/allow <id> [имя]` | Только админ (`from.id == TELEGRAM_USER_ID`) | Валидирует положительный `int64` `<id>`, добавляет/обновляет запись в `allowed_users`. |
| `/revoke <id>` | Только админ (`from.id == TELEGRAM_USER_ID`) | Запрещает отзывать самого себя (`TELEGRAM_USER_ID`). В одной транзакции SQLite выполняет `DELETE FROM allowed_users WHERE user_id = ?`, `DELETE FROM pwa_sessions WHERE user_id = ?`, `DELETE FROM pwa_login_codes WHERE user_id = ?`. |
| `/users` | Только админ (`from.id == TELEGRAM_USER_ID`) | Выводит список всех `allowed_users` (`user_id`, пометка `label`, отметка админа, дата добавления). |

### 7.2. Двойная аутентификация HTTP API (`internal/auth`)

Каждый защищённый запрос к `/api/*` аутентифицируется одним из двух механизмов и проверяет, что `user_id` **прямо сейчас** присутствует в `allowed_users` (поэтому `/revoke` мгновенно блокирует доступ в обоих каналах):

1. **Канал Telegram Mini App (`Authorization: tma <raw_init_data>`):**
   - Разбор `<raw_init_data>` через `url.ParseQuery`, отказ `401` при дублирующихся ключах или отсутствии `hash`.
   - Сборка `dataCheckString` из отсортированных пар `key=value` (кроме `hash`) через `\n`.
   - `secretKey = HMAC-SHA256(key="WebAppData", msg=TELEGRAM_BOT_TOKEN)`.
   - `expectedHash = HMAC-SHA256(key=secretKey, msg=dataCheckString)`, сравнение с hex-декодированным `hash` строго через **`hmac.Equal`**.
   - Проверка `auth_date` (не старше `INIT_DATA_MAX_AGE_SECONDS` и не из будущего более чем на 60 сек).
   - Проверка наличия `user.id` в таблице `allowed_users` (при отсутствии → `403 forbidden`).

2. **Канал установленной PWA (Cookie сессии + CSRF):**
   - Вход `POST /api/auth/pwa-login` принимает `{ "code": "123456" }`:
     - **Защита от перебора (`internal/auth/ratelimit.go`):** не более 5 попыток в минуту с одного IP и не более 20 попыток в минуту глобально (при превышении → `429 rate_limited` с заголовком `Retry-After: 60`). Дополнительно при неверном коде инкрементируется `failed_attempts` у активных неистёкших записей `pwa_login_codes`, и при `failed_attempts >= 5` код немедленно удаляется.
     - Ищется неистёкшая строка в `pwa_login_codes` путём constant-time сверки `SHA-256(code)`, проверяется наличие `user_id` в `allowed_users`. Использованный код удаляется в той же транзакции.
     - Генерируется случайный `rawToken` (32 байта `crypto/rand`, `base64.RawURLEncoding`) и `csrfToken` (32 байта `crypto/rand`, `base64.RawURLEncoding`). В `pwa_sessions` сохраняется `SHA-256(rawToken)` и `csrfToken`.
     - В `APP_ENV=prod` устанавливается cookie:
       `__Host-session=<rawToken>; Path=/; Max-Age=<PWA_SESSION_TTL_DAYS*86400>; HttpOnly; Secure; SameSite=Lax` (без `Domain`).
       *(В локальном `APP_ENV=dev` по `http://127.0.0.1` используется имя `dev_session` без `Secure` и без префикса `__Host-`, так как браузеры отклоняют `__Host-` без HTTPS).*
   - Для всех изменяющих запросов (`POST`, `PUT`, `PATCH`, `DELETE`), аутентифицированных по cookie (без заголовка `Authorization: tma`), сервер обязан проверить:
     1. `net/http.CrossOriginProtection` (встроенная защита Go 1.25+ по `Sec-Fetch-Site` / `Origin`);
     2. заголовок `X-CSRF-Token`, сравниваемый через `hmac.Equal` с `pwa_sessions.csrf_token` текущей сессии (отсутствие или несовпадение → `403 forbidden`). Клиент получает актуальный `csrfToken` из ответа `POST /api/auth/pwa-login` и `GET /api/auth/me` / `GET /api/state`.

3. **Локальный Dev-обход (`DEV_BYPASS_AUTH=true`):**
   - Допустим строго при `APP_ENV=dev`, loopback `LISTEN_ADDR` и пустом `PUBLIC_ORIGIN`. При отсутствии и заголовка `Authorization`, и cookie запрос выполняется от имени `TELEGRAM_USER_ID`.

### 7.3. Владение записями и гигиена логов

- Любой SQL-запрос чтения, изменения или удаления предметных таблиц обязан включать `WHERE ... user_id = ?` с `userID` из проверенного серверного контекста. Попытка обратиться к чужому UUID возвращает `404 not_found` (не раскрывая существование записи).
- При вставке дочерних ссылок (например, `exercise_id` в `day_template_items` или `workout_exercises`, `template_id` в `workouts`) в той же транзакции проверяется, что связанный объект принадлежит этому же `user_id` (иначе `422 validation_failed`).
- Никогда не логировать `TELEGRAM_BOT_TOKEN`, `Authorization`, `initData`, `Cookie`, `Set-Cookie`, `X-CSRF-Token` и 6-значные коды `/pwa`.

---

## 8. Офлайн-архитектура и протокол синхронизации

### 8.1. Работа клиента без интернета

1. **Service Worker (`vite-plugin-pwa`):**
   - Стратегия `generateSW` (`registerType: 'autoUpdate'`), precache всех ассетов сборки (`index.html`, JS, CSS, SVG/PNG иконки), `navigateFallback: '/index.html'` (исключая `/api/*` и `/healthz`).
   - В `web/index.html` скрипт `https://telegram.org/js/telegram-web-app.js` подключать так, чтобы его недоступность в полном офлайне при открытии установленной PWA **не блокировала** рендер приложения (`async` / локальная проверка `window.Telegram?.WebApp`).
2. **Локальная база `IndexedDB`:**
   - В `localStorage` хранится только последний подтверждённый `activeUserId` (и `csrfToken` для PWA), чтобы при холодном старте без сети открыть нужную базу `workout-db-<userId>`.
   - Внутри `workout-db-<userId>` три хранилища (`objectStore`):
     - `snapshot` — последняя синхронизированная копия справочника упражнений, шаблонов дней, истории завершённых тренировок, замеров веса тела и настроек.
     - `activeWorkout` — полное текущее состояние незавершённой тренировки (обновляется мгновенно на каждое изменение веса/повторов и каждое нажатие галочки `✓`, а также хранит `restTimerEndsAtMs`).
     - `outbox` — упорядоченная очередь мутаций `{ seq, opId, type, payload, createdAt }` для отправки на сервер.
3. **Мгновенный отклик UI:**
   - Пользователь стартует тренировку, меняет веса/повторы, нажимает галочки `✓`, добавляет упражнения на лету и завершает тренировку **целиком поверх локального состояния `IndexedDB`**. Сетевой запрос никогда не блокирует нажатие галочки в зале.
   - При каждом значимом действии (старт тренировки, нажатие галочки, завершение тренировки, изменение шаблона/упражнения, запись веса тела) клиент кладёт операцию в `outbox` и в фоне запускает `flushOutbox()`, если `navigator.onLine == true`.

### 8.2. Типы идемпотентных операций `POST /api/sync`

Каждая операция в батче имеет `opId` (UUIDv4), `type` и `payload`. Сервер применяет операции по порядку; в рамках каждой операции проверяет `INSERT INTO sync_operations (user_id, op_id, op_type, applied_at) VALUES (?, ?, ?, ?) ON CONFLICT(user_id, op_id) DO NOTHING`. Если `op_id` уже был применён ранее — операция считается успешно выполненной без повторного эффекта.

Поддерживаемые `type` в `POST /api/sync`:
- `exercise_upsert` — `{ id, name, isArchived }` (создание/переименование/архивация упражнения в справочнике).
- `exercise_delete` — `{ id }` (удаление неиспользуемого упражнения или перевод в архив, если уже есть в истории).
- `template_upsert` — `{ id, name, position, items: [{ exerciseId, workingSetsCount, targetReps }] }` (создание или полное обновление дня-шаблона).
- `template_delete` — `{ id }`.
- `workout_save_active` — `{ id, templateId, titleSnapshot, workoutDate, startedAt, exercises: [{ exerciseId, sets: [{ isWarmup, weightKg, reps, completed, completedAt }] }] }` (сохранение/обновление черновика активной тренировки на сервере; игнорируется, если тренировка с этим `id` уже имеет `status = 'completed'`).
- `workout_complete` — `{ id, templateId, titleSnapshot, workoutDate, startedAt, finishedAt, updateTemplate: boolean, exercises: [...] }` (фиксация завершённой тренировки только с выполненными подходами и опциональное обновление `day_template_items` в одной транзакции).
- `workout_update_completed` — `{ id, workoutDate, exercises: [...] }` (редактирование прошлой тренировки из истории).
- `workout_delete` — `{ id }` (удаление черновика или прошлой тренировки).
- `body_weight_upsert` — `{ id, measuredDate, weightKg }` (`UPSERT` по `(user_id, measured_date)`).
- `body_weight_delete` — `{ id }`.
- `settings_update` — `{ restSeconds, timeZone? }`.

После обработки батча `POST /api/sync` возвращает список подтверждённых `appliedOpIds` и свежий `StateDTO`, чтобы клиент одним ответом очистил `outbox` и обновил `snapshot`.

---

## 9. HTTP API контракт (`internal/httpapi`)

- Все ответы `/api/*` возвращают `Content-Type: application/json; charset=utf-8` и `Cache-Control: no-store`.
- Лимит тела запроса: `http.MaxBytesReader`:
  - `256 KiB` для `POST /api/sync` (чтобы вместить батч накопленных в офлайне тренировок, до 100 операций за запрос);
  - `32 KiB` для всех остальных эндпоинтов.
- Строгое декодирование JSON (`DisallowUnknownFields` и проверка отсутствия второго JSON-значения в потоке).
- Пустые срезы в Go всегда инициализируются как `make([]T, 0)`, чтобы в JSON сериализовался `[]`, а не `null`.
- Единый формат ошибки:
  ```json
  {
    "error": {
      "code": "validation_failed",
      "message": "Проверьте поля формы.",
      "fields": { "weightKg": "out_of_range" }
    },
    "requestId": "req_..."
  }
  ```
  Коды: `400 invalid_request`, `401 unauthenticated`, `403 forbidden`, `404 not_found`, `409 conflict`, `413 payload_too_large`, `415 unsupported_media_type`, `422 validation_failed`, `429 rate_limited`, `500 internal_error`.

### Эндпоинты

| Метод и путь | Auth | Назначение |
|---|---|---|
| `GET /healthz` | Нет | Проверка готовности процесса и `db.PingContext`. Ответ `200 {"status":"ok"}`. |
| `GET /api/auth/me` | `tma` или `cookie` | Возвращает `{ "data": { "userId": "123", "isAdmin": true, "authMode": "tma" \| "pwa", "csrfToken": "..." \| null } }`. Используется клиентом при старте для проверки сессии. |
| `POST /api/auth/pwa-login` | Нет (rate-limited) | Тело `{ "code": "123456" }`. При успехе ставит cookie сессии и возвращает `200` с объектом из `/api/auth/me`. |
| `POST /api/auth/logout` | `cookie` + CSRF | Удаляет текущую строку из `pwa_sessions` и очищает cookie. Ответ `200 {"data":{"ok":true}}`. |
| `GET /api/state` | `tma` или `cookie` | Полный снимок данных пользователя: `settings`, `exercises`, `templates`, `activeWorkout`, `workouts` (последние 200 завершённых тренировок с подходами), `bodyWeights` (последние 365 замеров), `summary` (сводка и PR), `today`. |
| `POST /api/sync` | `tma` или (`cookie` + CSRF) | Принимает `{ "operations": SyncOpDTO[] }` (от 1 до 100 операций). Возвращает `{ "data": { "appliedOpIds": string[], "state": StateDTO } }`. |

*(Прямые CRUD-операции клиента также могут идти через единый `POST /api/sync`, чтобы онлайн- и офлайн-путь записи использовали один и тот же проверенный код без дублирования двух параллельных API).*

### Границы валидации данных

- `UUID` (`id`, `opId`, `exerciseId`, `templateId`, `workoutId`): строгий канонический UUIDv4 в нижнем регистре (36 символов).
- Названия упражнений и дней-шаблонов: после `trim` от `1` до `100` Unicode runes.
- Число упражнений в одном шаблоне или одной тренировке: от `1` до `40`.
- Число подходов в одном упражнении тренировки: от `1` до `30`.
- `weightKg` подхода: конечное число (`!math.IsNaN && !math.IsInf`), `0 <= weightKg <= 2000`.
- `reps` подхода: целое `0 <= reps <= 1000` (при `completed == true` строго `reps >= 1`).
- `weightKg` собственного веса тела: конечное число `20 <= weightKg <= 400`, `measuredDate` — валидная календарная дата `YYYY-MM-DD`.

---

## 10. Требования к Frontend (Vue 3.5 + TS + Vite + PWA)

### 10.1. Адаптация под Telegram Mini App и автономную PWA

- При запуске проверять `window.Telegram?.WebApp?.initData`:
  - Если `initData` непустой — режим **TMA**: вызвать `ready()`, `expand()`, отправлять `Authorization: tma <initData>`.
  - Если `initData` пустой — режим **PWA / Browser**:
    - Если есть локальный кэш `activeUserId` и `snapshot` в `IndexedDB` — **сразу мгновенно отрендерить интерфейс из `IndexedDB`** (даже без интернета!), а запрос `GET /api/auth/me` и синхронизацию выполнить в фоне.
    - Если локального кэша ещё нет (первый запуск) или сервер вернул `401` — показать лаконичный экран `PwaLoginScreen.vue`: поле ввода 6-значного кода (`inputmode="numeric"`, `autocomplete="one-time-code"`) и подсказка «Отправьте боту команду `/pwa` и введите полученный 6-значный код».

### 10.2. Компоновка и UX одной рукой в зале

- **Каркас экрана (`100dvh`):**
  ```css
  .mobile-shell { height: 100dvh; display: flex; flex-direction: column; overflow: hidden; }
  .page-viewport { flex: 1; min-height: 0; overflow-y: auto; }
  .bottom-nav { flex: none; padding-bottom: env(safe-area-inset-bottom, 0px); }
  ```
  Не применять `transform` к `.mobile-shell`, чтобы не ломать позиционирование и системные области.
- **Нижняя навигация (3 вкладки):**
  1. **«Тренировка»** — список дней-шаблонов с кнопкой «Начать» на каждом дне (или экран активной тренировки, если она уже идёт) + управление шаблонами и справочником упражнений.
  2. **«История»** — лента завершённых тренировок по датам (с тоннажем, длительностью, числом упражнений и бейджами `PR`), просмотр/редактирование/удаление любой тренировки.
  3. **«Прогресс»** — карточки сводки (`За неделю`, `За 30 дней`, `Серия недель`, `Тоннаж 30 дн.`), выбор упражнения из справочника с SVG-графиками (`Рабочий вес`, `Расчётный 1ПМ`, `Тоннаж` + рекорды `PR`) и блок «Вес тела» (быстрый ввод замера на сегодня + SVG-график).
- **Индикатор синхронизации:** компактная ненавязчивая точка/плашка в шапке («Офлайн · сохранено на устройстве (N)» → «Синхронизировано»), никогда не перекрывающая кнопки подходов модальными ошибками сети.
- **Карточка упражнения на активной тренировке:**
  - Заголовок упражнения + меню (`Добавить упражнение`, `Заменить`, `Убрать`, `Вверх/Вниз`).
  - Таблица подходов без открытия модалок:
    - Строка 1 всегда помечена бейджем **`Р` (Разминка)** приглушённым цветом; строки ниже — **`1`, `2`, `3`… (Рабочие)**.
    - Колонки: `№/Р` | `Прошлый` | `Вес (кг)` (`inputmode="decimal"`, автовыделение текста при фокусе `select()`) | `Повторы` (`inputmode="numeric"`, автовыделение при фокусе) | крупная кнопка-галочка `✓` (`min-width: 44px; min-height: 44px`).
    - Под таблицей компактные кнопки `+ Подход` и быстрые шаги корректировки активного поля (`-2.5`, `+2.5 кг` / `-1`, `+1`).
- **Таймер отдыха и экран:**
  - Плавающая панель `RestTimerBar.vue` над нижней навигацией: обратный отсчёт `М:СС`, полоса прогресса, кнопки `-15с`, `+30с`, `×`.
  - Пока открыт экран активной тренировки, запрашивать `navigator.wakeLock?.request('screen')` и переподключать его при `visibilitychange -> visible`.

### 10.3. Качество кода на фронтенде

- `strict: true` в `tsconfig.json`, проверка `vue-tsc --noEmit`.
- Все ответы сервера проходят runtime-валидацию от `unknown` в `src/api/guards.ts` (никаких непроверенных `as StateDTO`).
- Полный запрет `v-html` (защита от XSS).
- Модальные окна и нижние шторки — через нативный `<dialog>` (`showModal()` / `close()`) с корректной обработкой `Escape` / системной кнопки «Назад».

---

## 11. Развёртывание на Ubuntu VPS (`scripts/install-ubuntu.sh` и `DEPLOY.md`)

Реализовать повторяемый установщик по корпоративному стандарту:

- Целевой каталог: `/opt/workout-assistant` (релизы, `current`, `data/workout.db`, `.env` с правами `0600`, `.tools/`).
- Системный пользователь: `workout-assistant` (`--system`, без login shell).
- Команды `scripts/install-ubuntu.sh`:
  1. `sudo ./scripts/install-ubuntu.sh prepare <ДОМЕН>`:
     - Блокировка параллельного запуска через `flock`.
     - Проверка Ubuntu (`amd64` / `arm64`) и прав `root`.
     - Если `/opt/workout-assistant/.env` уже существует — проверить совпадение `PUBLIC_ORIGIN` с `https://<ДОМЕН>` (при расхождении завершиться с понятной ошибкой до правок Caddy).
     - Доустановка только отсутствующих пакетов (`caddy`, `curl`, `sqlite3`, `ca-certificates`).
     - Проверка/скачивание фиксированных версий Go и Node.js в `.tools/` с проверкой `SHA-256` и переиспользованием кэша.
     - Создание `.env` из `.env.example` атомарно **только при его отсутствии** (никогда не перезатирать существующий `.env`).
     - Сборка Go-бинарника и `web/dist` (`npm ci && npm run build`) во временной директории от непривилегированного пользователя и атомарное переключение `/opt/workout-assistant/current`.
     - Настройка `/etc/systemd/system/workout-assistant.service` и `/etc/caddy/sites/workout-assistant.caddy` с проверкой `caddy validate`.
  2. `sudo ./scripts/install-ubuntu.sh start`:
     - Проверка, что в `.env` выставлены `APP_ENV=prod`, `DEV_BYPASS_AUTH=false` и заполнены `TELEGRAM_BOT_TOKEN` и `TELEGRAM_USER_ID` (без `REPLACE_ME`; сами значения секретов в консоль не выводить).
     - Запуск/перезапуск `workout-assistant` и `caddy`, ожидание `200 OK` на локальном и публичном `/healthz`.
     - Вывод итогового HTTPS URL, команд `journalctl -u workout-assistant -f` и команды консистентного бэкапа SQLite (`sqlite3 /opt/workout-assistant/data/workout.db ".backup '/opt/workout-assistant/data/backup.db'"`).
- В `DEPLOY.md` описать создание бота в `@BotFather`, первую установку, вход в Mini App через `/start`, привязку офлайн-PWA через `/pwa`, управление доступом друзей (`/allow`, `/revoke`, `/users`), обновление и резервное копирование.

---

## 12. Обязательные тесты и критерии приёмки

Подготовка тестов и прогон проверок выполняются при реализации сервиса:

1. **Юнит-тесты доменной математики (`internal/domain/stats_test.go`):**
   - **Тоннаж с разминкой:** разминочный подход `40 кг × 10` (`is_warmup=true`) + 3 рабочих `80 кг × 8` (`is_warmup=false`) → тоннаж упражнения равен `400 + 1920 = 2320 кг`.
   - **Исключение разминки из рабочего веса, 1ПМ и PR:** если в разминке ошибочно или намеренно стоит `100 кг × 1`, а рабочие `80 кг × 8`, то `maxWorkingWeightKg = 80`, `estimated1RMKg = 80 * (1 + 8/30) = 101.33...`, рекорд `bestWeightPR = 80` (разминка не попадает в PR и 1ПМ).
   - **Краевые случаи 1ПМ:** при `reps = 1` 1ПМ равен ровно `weightKg`; при `weightKg = 0` (подход со своим весом) 1ПМ равен `0`; неотмеченные подходы (`completed = false`) не учитываются ни в тоннаже, ни в 1ПМ.
   - **Автоподстановка:** корректно берёт разминочный и рабочие подходы из последней завершённой тренировки по этому упражнению (в том числе из другого дня сплита) и дублирует последний рабочий подход при увеличении числа подходов.
   - **Серия недель (`streakWeeks`):** сохраняется на начале новой недели до проведения первой тренировки недели и обнуляется только при пропуске целой календарной недели ISO.
2. **Тесты аутентификации и безопасности (`internal/auth/auth_test.go`):**
   - Валидный `Telegram.WebApp.initData` для пользователя из `allowed_users` → успех; битый `hash` или просроченный `auth_date` → `401`; валидная подпись пользователя вне `allowed_users` → `403`.
   - Код `/pwa`: успешный обмен на cookie-сессию, одноразовость кода (повторный ввод того же кода → `401`), истечение через 5 минут, сжигание кода после 5 неверных попыток, срабатывание `429` с `Retry-After` при переборе.
   - Cookie-сессия: мутирующий запрос без `X-CSRF-Token` или с чужим `X-CSRF-Token` → `403`.
   - Защита прод-конфига: `APP_ENV=prod` с `DEV_BYPASS_AUTH=true` или не-HTTPS `PUBLIC_ORIGIN` завершает старт с ошибкой.
3. **Тесты изоляции пользователей и синхронизации (`internal/store/sqlite_test.go`, `internal/httpapi/server_test.go`):**
   - Пользователь `B` из `allowed_users` не видит упражнения, шаблоны, тренировки и вес тела пользователя `A` и при попытке изменить/удалить их по UUID получает `404` / `422`.
   - Отправка одного и того же батча `POST /api/sync` дважды с одинаковыми `opId` не создаёт дублей и возвращает один и тот же результат.
   - Завершение тренировки с `updateTemplate = false` не меняет `day_template_items`, а с `updateTemplate = true` обновляет состав шаблона дня.
   - Выполнение `/revoke <userB>` мгновенно делает недействительными и `Authorization: tma`, и ранее выданную PWA cookie-сессию пользователя `B` (`403` / `401`), но при повторном `/allow <userB>` его прежние тренировки сохранены.
4. **Тесты Telegram-бота (`internal/bot/bot_test.go`):**
   - Только `TELEGRAM_USER_ID` может вызывать `/allow`, `/revoke`, `/users`; обычный допущенный пользователь получает отказ на админские команды, но может вызывать `/start` и `/pwa`.
   - Любые команды в групповых чатах игнорируются.
5. **Сборка и статические проверки:**
   - `go test -race ./...`
   - `go vet ./...`
   - `govulncheck ./...` (если установлен)
   - `cd web && npm ci && npm run typecheck && npm run build`
   - `bash -n scripts/install-ubuntu.sh`
