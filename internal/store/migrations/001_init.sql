CREATE TABLE allowed_users (
    user_id INTEGER PRIMARY KEY,
    label TEXT NOT NULL DEFAULT '',
    is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    added_by INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE user_settings (
    user_id INTEGER PRIMARY KEY,
    rest_seconds INTEGER NOT NULL DEFAULT 90 CHECK (rest_seconds BETWEEN 15 AND 600),
    time_zone TEXT NOT NULL DEFAULT 'Europe/Moscow',
    updated_at TEXT NOT NULL
);

CREATE TABLE pwa_login_codes (
    user_id INTEGER PRIMARY KEY REFERENCES allowed_users(user_id) ON DELETE CASCADE,
    code_hash BLOB NOT NULL UNIQUE,
    failed_attempts INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE pwa_sessions (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES allowed_users(user_id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_pwa_sessions_user ON pwa_sessions (user_id);

CREATE TABLE exercises (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    name_key TEXT NOT NULL,
    is_archived INTEGER NOT NULL DEFAULT 0 CHECK (is_archived IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (user_id, name_key)
);
CREATE INDEX idx_exercises_user ON exercises (user_id, is_archived, name);

CREATE TABLE day_templates (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_day_templates_user ON day_templates (user_id, position);

CREATE TABLE day_template_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    template_id TEXT NOT NULL REFERENCES day_templates(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL,
    exercise_id TEXT NOT NULL REFERENCES exercises(id) ON DELETE RESTRICT,
    position INTEGER NOT NULL,
    working_sets_count INTEGER NOT NULL DEFAULT 3 CHECK (working_sets_count BETWEEN 1 AND 20),
    target_reps INTEGER NOT NULL DEFAULT 10 CHECK (target_reps BETWEEN 1 AND 200)
);
CREATE INDEX idx_day_template_items_tpl ON day_template_items (template_id, position);

CREATE TABLE workouts (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL,
    template_id TEXT REFERENCES day_templates(id) ON DELETE SET NULL,
    title_snapshot TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'completed')),
    workout_date TEXT NOT NULL,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_workouts_user_status_date ON workouts (user_id, status, workout_date DESC, started_at DESC);
CREATE UNIQUE INDEX idx_workouts_one_active ON workouts (user_id) WHERE status = 'active';

CREATE TABLE workout_exercises (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workout_id TEXT NOT NULL REFERENCES workouts(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL,
    exercise_id TEXT NOT NULL REFERENCES exercises(id) ON DELETE RESTRICT,
    position INTEGER NOT NULL
);
CREATE INDEX idx_workout_exercises_w ON workout_exercises (workout_id, position);

CREATE TABLE workout_sets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workout_exercise_id INTEGER NOT NULL REFERENCES workout_exercises(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    is_warmup INTEGER NOT NULL DEFAULT 0 CHECK (is_warmup IN (0, 1)),
    weight_kg REAL NOT NULL DEFAULT 0 CHECK (weight_kg BETWEEN 0 AND 2000),
    reps INTEGER NOT NULL DEFAULT 0 CHECK (reps BETWEEN 0 AND 1000),
    completed INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    completed_at TEXT,
    CHECK (completed = 0 OR reps >= 1)
);
CREATE INDEX idx_workout_sets_we ON workout_sets (workout_exercise_id, position);

CREATE TABLE body_weight_logs (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL,
    measured_date TEXT NOT NULL,
    weight_kg REAL NOT NULL CHECK (weight_kg BETWEEN 20 AND 400),
    updated_at TEXT NOT NULL,
    UNIQUE (user_id, measured_date)
);
CREATE INDEX idx_body_weight_user_date ON body_weight_logs (user_id, measured_date DESC);

CREATE TABLE sync_operations (
    user_id INTEGER NOT NULL,
    op_id TEXT NOT NULL,
    op_type TEXT NOT NULL,
    applied_at TEXT NOT NULL,
    PRIMARY KEY (user_id, op_id)
);
