CREATE TABLE IF NOT EXISTS otp_logs (
    id              TEXT PRIMARY KEY,
    otp_id          TEXT NOT NULL,
    namespace       TEXT NOT NULL,
    identifier_hash TEXT NOT NULL,
    channel         TEXT NOT NULL CHECK (channel IN ('sms', 'email', 'whatsapp', 'telegram')),
    purpose         TEXT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('sent', 'resent', 'verified', 'expired', 'failed', 'max_attempts')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    provider        TEXT,
    provider_msg_id TEXT,
    error_message   TEXT,
    sent_at         TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    verified_at     TIMESTAMP,
    expires_at      TIMESTAMP NOT NULL,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_otp_logs_otp_id     ON otp_logs(otp_id);
CREATE INDEX IF NOT EXISTS idx_otp_logs_namespace  ON otp_logs(namespace);
CREATE INDEX IF NOT EXISTS idx_otp_logs_identifier ON otp_logs(identifier_hash);
CREATE INDEX IF NOT EXISTS idx_otp_logs_sent_at    ON otp_logs(sent_at DESC);
CREATE INDEX IF NOT EXISTS idx_otp_logs_status     ON otp_logs(status);
