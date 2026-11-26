# Database Schema

The OTP service uses a **tiered persistence model** via a Go `AuditStore` interface so you don't have to pay for or operate PostgreSQL until you need it:

| Mode | `AUDIT_DRIVER` | Best For |
|---|---|---|
| **None** | `none` | Ultra-lean Phase 1 — Redis only, app keys in `config.toml` |
| **SQLite (WAL)** | `sqlite` | Single-VPS Phase 1 — zero extra RAM, file on disk |
| **PostgreSQL** | `postgres` | Multi-instance Phase 2+ — full analytics & concurrency |

> OTP tokens themselves are **never** stored in SQLite or PostgreSQL. They live in Redis with TTL. The SQL database stores only app credentials and after-the-fact audit records.

---

## Tables

### `apps`

Stores the registered client applications that are allowed to use the OTP service.

```sql
CREATE TABLE apps (
    id              TEXT        PRIMARY KEY DEFAULT gen_random_uuid()::TEXT,
    namespace       TEXT        NOT NULL UNIQUE,     -- e.g. "app-a", "app-b"
    secret_hash     TEXT        NOT NULL,            -- bcrypt hash of the secret
    name            TEXT        NOT NULL,            -- human-readable label
    description     TEXT,
    is_active       BOOLEAN     NOT NULL DEFAULT TRUE,
    allowed_channels TEXT[]     NOT NULL DEFAULT ARRAY['sms','email'],
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Index for fast lookup by namespace on every request
CREATE UNIQUE INDEX idx_apps_namespace ON apps(namespace);
```

**Column notes:**

| Column | Detail |
|---|---|
| `namespace` | The username in HTTP Basic Auth. e.g. `mobile-app`, `web-app` |
| `secret_hash` | `HMAC-SHA256(secret, API_KEY_PEPPER)`. The raw secret is never stored. |
| `allowed_channels` | Optional whitelist. e.g. `{sms}` prevents this app from sending emails |
| `is_active` | Set to `false` to revoke an app's access without deleting records |

---

### `otp_logs`

Immutable audit log. One row per OTP lifecycle event.

```sql
CREATE TYPE otp_status AS ENUM (
    'sent',
    'resent',
    'verified',
    'expired',
    'failed',
    'max_attempts'
);

CREATE TABLE otp_logs (
    id              TEXT        PRIMARY KEY DEFAULT gen_random_uuid()::TEXT,
    otp_id          TEXT        NOT NULL,            -- the opaque ID returned to client
    app_id          TEXT        NOT NULL REFERENCES apps(id) ON DELETE RESTRICT,
    identifier_hash TEXT        NOT NULL,            -- SHA-256(identifier) — no raw PII
    channel         TEXT        NOT NULL CHECK (channel IN ('sms', 'email', 'whatsapp')),
    purpose         TEXT        NOT NULL,
    status          otp_status  NOT NULL,
    attempts        SMALLINT    NOT NULL DEFAULT 0,
    metadata        JSONB,                           -- arbitrary data from client
    provider        TEXT,                            -- e.g. "fast2sms", "smtp-zoho"
    provider_msg_id TEXT,                            -- ID returned by SMS/email provider
    error_message   TEXT,                            -- populated on failure
    sent_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    verified_at     TIMESTAMPTZ,
    expires_at      TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Query patterns
CREATE INDEX idx_otp_logs_otp_id        ON otp_logs(otp_id);
CREATE INDEX idx_otp_logs_app_id        ON otp_logs(app_id);
CREATE INDEX idx_otp_logs_identifier    ON otp_logs(identifier_hash);
CREATE INDEX idx_otp_logs_sent_at       ON otp_logs(sent_at DESC);
CREATE INDEX idx_otp_logs_status        ON otp_logs(status);
```

**Column notes:**

| Column | Detail |
|---|---|
| `otp_id` | Matches the `otpId` returned from `/send`. Ties log rows together across events. |
| `identifier_hash` | `HMAC-SHA256(normalized_identifier, AUDIT_PEPPER)`. PII is never stored in plaintext and cannot be rainbow-tabled. |
| `provider_msg_id` | Message SID / delivery receipt ID from the SMS/email provider |
| `metadata` | JSONB from client — stored as-is for debugging |
| `attempts` | Incremented on each failed verify; updated in-place |
| `status` | Final lifecycle status; `sent` → (`resent`)* → `verified` or `expired` or `max_attempts` |

---

### `rate_limit_overrides` (optional, Phase 2)

Per-namespace or per-identifier custom rate limit overrides for special cases.

```sql
CREATE TABLE rate_limit_overrides (
    id              TEXT        PRIMARY KEY DEFAULT gen_random_uuid()::TEXT,
    app_id          TEXT        REFERENCES apps(id) ON DELETE CASCADE,
    identifier_hash TEXT,                           -- NULL = applies to entire namespace
    max_sends_per_hour  SMALLINT NOT NULL DEFAULT 10,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(app_id, identifier_hash)
);
```

---

## Migrations

Migrations are managed with [`golang-migrate`](https://github.com/golang-migrate/migrate).

```
migrations/
├── 000001_create_apps.up.sql
├── 000001_create_apps.down.sql
├── 000002_create_otp_logs.up.sql
├── 000002_create_otp_logs.down.sql
└── 000003_create_rate_limit_overrides.up.sql
```

**Run migrations:**
```bash
migrate -path ./migrations \
        -database "postgres://user:pass@localhost:5432/otpservice?sslmode=disable" \
        up
```

---

## Privacy Considerations

- **Raw phone numbers and email addresses are never stored** in SQLite or PostgreSQL
- Identifiers are normalized (E.164 for phones, lowercase+trim for emails) and stored as `HMAC-SHA256(identifier, AUDIT_PEPPER)` — keyed one-way hash, immune to rainbow tables
- Raw OTP codes are never stored anywhere (only bcrypt hashes in Redis)
- `metadata` JSONB/TEXT from the client is stored as-is — **clients must not include raw PII here**
- **Automated 90-day retention:** A daily cleanup job (`DELETE FROM otp_logs WHERE sent_at < NOW() - INTERVAL '90 days'`) prevents unbounded disk growth on small VPSs

---

## Useful Queries

```sql
-- OTP send volume by app in last 24 hours
SELECT a.namespace, COUNT(*) AS sent
FROM otp_logs l
JOIN apps a ON a.id = l.app_id
WHERE l.status = 'sent' AND l.sent_at > NOW() - INTERVAL '24 hours'
GROUP BY a.namespace
ORDER BY sent DESC;

-- Failure rate by channel
SELECT channel,
       COUNT(*) FILTER (WHERE status = 'sent')     AS sent,
       COUNT(*) FILTER (WHERE status = 'verified')  AS verified,
       COUNT(*) FILTER (WHERE status = 'failed')    AS failed,
       ROUND(
         COUNT(*) FILTER (WHERE status = 'verified')::NUMERIC
         / NULLIF(COUNT(*) FILTER (WHERE status IN ('sent','resent')), 0) * 100,
         2
       ) AS verify_rate_pct
FROM otp_logs
WHERE sent_at > NOW() - INTERVAL '7 days'
GROUP BY channel;

-- Most-failed identifiers (for fraud detection)
SELECT identifier_hash, COUNT(*) AS failed_attempts
FROM otp_logs
WHERE status = 'max_attempts'
  AND sent_at > NOW() - INTERVAL '1 hour'
GROUP BY identifier_hash
ORDER BY failed_attempts DESC
LIMIT 20;
```
