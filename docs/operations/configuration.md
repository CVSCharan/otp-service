# Configuration

The OTP service is configured via a TOML config file and/or environment variables. Environment variables take precedence over the config file (useful for Docker and CI).

---

## Config File Location

Default: `config/config.toml`

Override with the `--config` flag:
```bash
./otpgateway --config /etc/otpservice/config.toml
```

---

## Full Config Reference

### Server

```toml
[server]
# Port to listen on
port = 3000

# Host to bind to (use "0.0.0.0" in Docker)
host = "0.0.0.0"

# Request read timeout
read_timeout = "10s"

# Request write timeout
write_timeout = "30s"

# Idle connection timeout
idle_timeout = "60s"

# Log level: "debug" | "info" | "warn" | "error"
log_level = "info"

# Log format: "json" | "text"
log_format = "json"
```

| Env Override | Type | Default |
|---|---|---|
| `SERVER_PORT` | int | `3000` |
| `SERVER_HOST` | string | `0.0.0.0` |
| `LOG_LEVEL` | string | `info` |
| `LOG_FORMAT` | string | `json` |

---

### Redis

```toml
[redis]
# Redis connection URL
url = "redis://localhost:6379/0"

# Redis password (leave empty if none)
password = ""

# Connection pool size
pool_size = 20

# Minimum idle connections
min_idle_conns = 5

# Dial timeout
dial_timeout = "3s"

# Read/write timeout
read_timeout = "2s"
write_timeout = "2s"
```

| Env Override | Type | Default |
|---|---|---|
| `REDIS_URL` | string | `redis://localhost:6379/0` |
| `REDIS_PASSWORD` | string | `""` |
| `REDIS_POOL_SIZE` | int | `20` |

---

### Database / Audit Store

Supports three modes: `"none"` (Redis only), `"sqlite"` (single-VPS file DB), or `"postgres"` (multi-instance).

```toml
[database]
# Driver: "none" | "sqlite" | "postgres"
driver = "sqlite"

# SQLite path (when driver = "sqlite")
sqlite_path = "/data/otp.db"

# PostgreSQL connection URL (when driver = "postgres")
url = "postgres://user:password@localhost:5432/otpservice?sslmode=disable"

# Max open connections (postgres only)
max_open_conns = 25

# Max idle connections (postgres only)
max_idle_conns = 10

# Connection max lifetime (postgres only)
conn_max_lifetime = "5m"

# Run migrations on startup
auto_migrate = true
```

| Env Override | Type | Default |
|---|---|---|
| `AUDIT_DRIVER` | string | `sqlite` |
| `SQLITE_PATH` | string | `/data/otp.db` |
| `DATABASE_URL` | string | — (required if `postgres`) |
| `DB_MAX_OPEN_CONNS` | int | `25` |
| `DB_AUTO_MIGRATE` | bool | `true` |

---

### OTP Settings

```toml
[otp]
# OTP code length (digits)
length = 6

# OTP expiry in seconds
expiry_seconds = 300

# Max verification attempts before OTP is voided
max_attempts = 5

# Resend cooldown in seconds
resend_cooldown_seconds = 60

# Max OTPs sent per identifier per hour
max_sends_per_hour = 3
```

| Env Override | Type | Default |
|---|---|---|
| `OTP_LENGTH` | int | `6` |
| `OTP_EXPIRY_SECONDS` | int | `300` |
| `OTP_MAX_ATTEMPTS` | int | `5` |
| `OTP_RESEND_COOLDOWN_SECONDS` | int | `60` |
| `OTP_MAX_SENDS_PER_HOUR` | int | `3` |

---

### Email (SMTP)

```toml
[email]
# SMTP server host
host = "smtp.gmail.com"

# SMTP port (587 = STARTTLS, 465 = SSL/TLS, 25 = plain)
port = 587

# SMTP username
username = "noreply@yourdomain.com"

# SMTP password (use App Password for Gmail)
password = "your_smtp_password"

# From address
from = "OTP Service <noreply@yourdomain.com>"

# Use STARTTLS (recommended for port 587)
starttls = true

# Skip TLS verification (never true in production)
skip_tls_verify = false

# Custom HTML email template path (optional)
# template_path = "config/email-template.html"
```

| Env Override | Type | Default |
|---|---|---|
| `SMTP_HOST` | string | — |
| `SMTP_PORT` | int | `587` |
| `SMTP_USER` | string | — |
| `SMTP_PASS` | string | — |
| `EMAIL_FROM` | string | — |
| `SMTP_STARTTLS` | bool | `true` |

---

### SMS Provider

Only one SMS provider is active at a time. Set `provider` to select which one.

```toml
[sms]
# Active SMS provider: "fast2sms" | "msg91" | "textlocal" | "http" | "mock"
provider = "fast2sms"
```

**Fast2SMS:**

```toml
[sms.fast2sms]
api_key   = "your_fast2sms_api_key"
sender_id = "OTPSVC"
route     = "dlt"           # "dlt" for DLT-registered templates, "q" for quick
template_id = "your_dlt_template_id"
```

**MSG91:**

```toml
[sms.msg91]
auth_key    = "your_msg91_auth_key"
template_id = "your_dlt_template_id"
sender_id   = "OTPSVC"
```

**Textlocal:**

```toml
[sms.textlocal]
api_key     = "your_textlocal_api_key"
sender      = "OTPSVC"
template_id = "your_dlt_template_id"
```

**HTTP (generic):**

```toml
[sms.http]
url             = "https://your-gateway.com/send"
method          = "POST"
body_template   = '{"to":"{{to}}","message":"Your OTP: {{otp}}. Valid 5 mins."}'
headers         = '{"Authorization": "Bearer your-token"}'
```

**Mock (for development/testing):**

```toml
[sms]
provider = "mock"
# OTPs are logged to stdout instead of sent
```

| Env Override | Type |
|---|---|
| `SMS_PROVIDER` | string |
| `FAST2SMS_API_KEY` | string |
| `FAST2SMS_SENDER_ID` | string |
| `FAST2SMS_ROUTE` | string |
| `FAST2SMS_TEMPLATE_ID` | string |
| `MSG91_AUTH_KEY` | string |
| `MSG91_TEMPLATE_ID` | string |
| `MSG91_SENDER_ID` | string |

---

### Apps (Multi-Tenant)

Apps can be defined in the config file or managed via the admin API (stored in PostgreSQL). Config-file apps override DB apps and are useful for bootstrap.

```toml
[[apps]]
namespace   = "mobile-app"
secret      = "CHANGE_ME_long_random_secret_1"
name        = "iOS / Android App"
channels    = ["sms", "email"]

[[apps]]
namespace   = "web-app"
secret      = "CHANGE_ME_long_random_secret_2"
name        = "Web Portal"
channels    = ["email"]

[[apps]]
namespace   = "admin-portal"
secret      = "CHANGE_ME_long_random_secret_3"
name        = "Admin Dashboard"
channels    = ["email"]
```

> **Important:** Config-file secrets are loaded at startup and their hashes are upserted into PostgreSQL. Remove raw secrets from config files in production — use environment variables or Docker secrets instead.

---

### Security & Peppers

```toml
[security]
# Secret pepper for HMAC-SHA256 hashing of audit log identifiers (min 32 chars)
audit_pepper = "CHANGE_ME_32_byte_random_pepper"

# Secret pepper for HMAC-SHA256 hashing of app API secrets (min 32 chars)
api_key_pepper = "CHANGE_ME_another_32_byte_pepper"

# Optional country-code allowlist for SMS (prevents SMS pumping to international numbers)
# Empty array [] = allow all countries
allowed_countries = ["IN"]
```

| Env Override | Type | Default |
|---|---|---|
| `AUDIT_PEPPER` | string | — (required if `AUDIT_DRIVER` != `none`) |
| `API_KEY_PEPPER` | string | — (required) |
| `ALLOWED_COUNTRIES` | comma-separated | `""` (all) |

---

### Metrics

```toml
[metrics]
# Enable Prometheus /metrics endpoint
enabled = true

# Metrics listen address (bind 0.0.0.0:9090 inside Docker so Prometheus container can scrape;
# do NOT expose port 9090 to the public internet)
address = "0.0.0.0:9090"
```

| Env Override | Type | Default |
|---|---|---|
| `METRICS_ENABLED` | bool | `true` |
| `METRICS_ADDRESS` | string | `0.0.0.0:9090` |

---

## Sample `.env` File

For Docker Compose deployments:

```env
# Server
SERVER_PORT=3000
LOG_LEVEL=info
LOG_FORMAT=json

# Redis
REDIS_URL=redis://redis:6379/0
REDIS_PASSWORD=your_strong_redis_password

# Database
DATABASE_URL=postgres://otpuser:your_pg_password@postgres:5432/otpservice?sslmode=disable

# OTP
OTP_EXPIRY_SECONDS=300
OTP_MAX_ATTEMPTS=5
OTP_MAX_SENDS_PER_HOUR=3

# Email
SMTP_HOST=smtp.zoho.in
SMTP_PORT=587
SMTP_USER=noreply@yourdomain.com
SMTP_PASS=your_smtp_password
EMAIL_FROM=OTP Service <noreply@yourdomain.com>

# SMS
SMS_PROVIDER=fast2sms
FAST2SMS_API_KEY=your_key_here
FAST2SMS_SENDER_ID=OTPSVC
FAST2SMS_ROUTE=dlt
FAST2SMS_TEMPLATE_ID=your_dlt_template_id
```

---

## Generating Secure Secrets

```bash
# Generate a 32-byte random secret for an app
openssl rand -base64 32

# Or using Go
go run -v ./cmd/gen-secret
```

---

## Configuration Priority

```
Environment Variables
        ↓ (override)
config.toml
        ↓ (override)
Built-in defaults
```
