CREATE TABLE IF NOT EXISTS apps (
    id               TEXT PRIMARY KEY,
    namespace        TEXT NOT NULL UNIQUE,
    secret_hash      TEXT NOT NULL,
    name             TEXT NOT NULL,
    description      TEXT,
    is_active        BOOLEAN NOT NULL DEFAULT TRUE,
    allowed_channels TEXT NOT NULL DEFAULT 'sms,email',
    created_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_apps_namespace ON apps(namespace);
