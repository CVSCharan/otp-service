# OTP Service

<p align="center">
  <img src="web/public/logo.svg" alt="OTP Service Logo" width="80" />
</p>

<p align="center">
  <strong>Production-ready, self-hosted OTP Gateway</strong><br/>
  SMS · Email · 2FA verification with a full Admin Control Plane
</p>

<p align="center">
  <a href="https://github.com/CVSCharan/otp-service/actions/workflows/ci.yml">
    <img src="https://github.com/CVSCharan/otp-service/actions/workflows/ci.yml/badge.svg" alt="CI" />
  </a>
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License" />
  </a>
  <img src="https://img.shields.io/badge/go-1.24+-00ADD8?logo=go" alt="Go 1.24+" />
  <img src="https://img.shields.io/badge/redis-7-DC382D?logo=redis" alt="Redis 7" />
  <img src="https://img.shields.io/badge/docker-ready-2496ED?logo=docker" alt="Docker" />
</p>

---

## Overview

**OTP Service** is a hardened, self-hosted fork of [`knadh/otpgateway`](https://github.com/knadh/otpgateway) that adds:

| Feature | Details |
|---|---|
| 🔐 **Security** | Atomic Redis Lua rate-limiting, bcrypt OTP hashing, HMAC-SHA256 API-key auth, 5-attempt login lockout |
| 📡 **Providers** | Fast2SMS, MSG91, Resend (Email) with circuit-breaker failover chain |
| 🛡️ **Admin Control Plane** | Full REST API with RBAC (Super Admin + Demo User), session revocation, audit logging |
| 🖥️ **Admin Dashboard** | React 18 + shadcn/ui SPA with Three.js 3D Security Core, Light/Dark themes, floating sidebar |
| 📊 **Observability** | Prometheus metrics, Alertmanager (Telegram), Grafana dashboards, 200-event ring-buffer audit log |
| 🐳 **Deploy-ready** | 3-stage Docker build, Docker Compose, Nginx reverse proxy, Let's Encrypt TLS |

> **Forked from**: `knadh/otpgateway` v3 — upstream OTP send/verify/resend flow retained; Admin Control Plane, security layer, and UI are entirely new.

---

## Architecture

```
┌─────────────────────────────────────────┐
│            Nginx (TLS termination)       │
└──────┬──────────────────────┬───────────┘
       │ /api/v1/*            │ /admin/*
       ▼                      ▼
┌─────────────┐      ┌─────────────────────┐
│  OTP API    │      │  Admin Control Plane │
│  (Go HTTP)  │      │  (RBAC REST API)     │
└──────┬──────┘      └──────┬──────────────┘
       │                    │
       ▼                    ▼
┌─────────────┐      ┌─────────────────────┐
│  Redis 7    │      │  Postgres (audit)    │
│  Lua scripts│      │  (optional)          │
└─────────────┘      └─────────────────────┘
       │
       ▼
┌──────────────────────────┐
│  Delivery Providers       │
│  Fast2SMS → MSG91 (SMS)   │
│  Resend (Email)           │
└──────────────────────────┘
```

---

## Quick Start

### Prerequisites

- Docker 24.0+ & Docker Compose v2.20+
- Git

### 1 — Clone

```bash
git clone https://github.com/CVSCharan/otp-service.git
cd otp-service
```

### 2 — Configure

```bash
cp .env.example .env        # then edit with real secrets
cp config.sample.toml config.toml
```

**Generate secrets:**

```bash
openssl rand -base64 32   # ADMIN_SECRET
openssl rand -base64 32   # AUDIT_PEPPER
openssl rand -base64 32   # API_KEY_PEPPER
openssl rand -base64 32   # REDIS_PASSWORD
```

Key `.env` values:

```env
ADMIN_EMAIL=admin@yourdomain.com
ADMIN_PASSWORD=YourStrongPassword123!
ADMIN_SECRET=<32-byte random>
AUDIT_PEPPER=<32-byte random>
API_KEY_PEPPER=<32-byte random>

# SMS provider (at least one required for live OTP)
FAST2SMS_API_KEY=your_key_here
# or
MSG91_AUTH_KEY=your_key
MSG91_TEMPLATE_ID=your_template
MSG91_SENDER_ID=YOURID

# Email (for Forgot Password OTP)
RESEND_API_KEY=re_xxxx
EMAIL_FROM=noreply@yourdomain.com

# Alerting (optional)
TELEGRAM_BOT_TOKEN=your_bot_token
TELEGRAM_CHAT_ID=your_chat_id
```

### 3 — Run

```bash
cd deploy
docker compose up -d
```

Admin dashboard: **http://localhost:3000/admin/**

Health check: `curl http://localhost:3000/api/health`

### 4 — With Monitoring (optional)

```bash
docker compose --profile monitoring up -d
```

- Prometheus: http://localhost:9090
- Grafana: http://localhost:3001 (admin / admin)

---

## API Reference

### V1 OTP API

> All V1 endpoints require `Authorization: Bearer <HMAC-SHA256-signed-key>` header.

| Method | Endpoint | Description |
|--------|----------|-------------|
| `POST` | `/api/v1/otp/send` | Generate & send an OTP |
| `POST` | `/api/v1/otp/verify` | Verify an OTP (atomic, single-use) |
| `POST` | `/api/v1/otp/resend` | Resend OTP (max 2 resends) |
| `GET`  | `/api/health` | Legacy health check |
| `GET`  | `/live` | Liveness probe (`status`, `uptime_seconds`) |
| `GET`  | `/ready` | Readiness probe (`redis`, `audit_db`) |

**Send OTP:**

```bash
curl -X POST http://localhost:3000/api/v1/otp/send \
  -H "Authorization: Bearer <your-api-key>" \
  -H "Content-Type: application/json" \
  -d '{
    "namespace": "myApp",
    "id": "user-123",
    "to": "+919876543210",
    "provider": "fast2sms",
    "ttl": 300,
    "max_attempts": 5
  }'
```

**Verify OTP:**

```bash
curl -X POST http://localhost:3000/api/v1/otp/verify \
  -H "Authorization: Bearer <your-api-key>" \
  -H "Content-Type: application/json" \
  -d '{
    "namespace": "myApp",
    "id": "user-123",
    "otp": "482910"
  }'
```

### Admin API

> All Admin endpoints require session cookie (login via `/admin/auth/login`).

| Method | Endpoint | Role | Description |
|--------|----------|------|-------------|
| `POST` | `/admin/auth/login` | — | Login (returns HttpOnly session cookie) |
| `POST` | `/admin/auth/logout` | Any | Logout & revoke session |
| `GET`  | `/admin/me` | Any | Current user info & permissions |
| `PUT`  | `/admin/password` | Super Admin | Change password (revokes all sessions) |
| `POST` | `/admin/forgot` | — | Request password reset OTP |
| `POST` | `/admin/reset` | — | Complete password reset |
| `GET`  | `/admin/apps` | Any | List all app namespaces |
| `POST` | `/admin/apps` | Super Admin | Create a new app/namespace |
| `PUT`  | `/admin/apps/{ns}` | Super Admin | Update app config |
| `DELETE` | `/admin/apps/{ns}` | Super Admin | Delete app |
| `POST` | `/admin/apps/{ns}/rotate` | Super Admin | Rotate API key |
| `POST` | `/admin/sandbox/send` | Any* | Test OTP send (sandbox) |
| `POST` | `/admin/sandbox/verify` | Any* | Test OTP verify (sandbox) |
| `GET`  | `/admin/stats` | Super Admin | Usage statistics |
| `GET`  | `/admin/logs` | Super Admin | Audit logs (filterable) |
| `GET`  | `/admin/alerts` | Super Admin | Active alert rules |
| `POST` | `/admin/alerts/test` | Super Admin | Trigger test alert |

> `*` Demo user has `otp:test` permission — can use sandbox but cannot view stats/logs.

---

## Security

- **OTP hashing**: bcrypt (cost=10) — OTPs never stored in plaintext
- **API key auth**: HMAC-SHA256 with `API_KEY_PEPPER` — prevents CPU DoS from bcrypt on every request
- **Identifier privacy**: Phone/email stored as `HMAC-SHA256(AUDIT_PEPPER + identifier)` — no PII in logs
- **Atomic rate limiting**: Redis Lua scripts prevent TOCTOU races on verify/resend
- **Session security**: HttpOnly signed cookie; version-incremented on password change to revoke all old tokens
- **Login lockout**: 5 failed attempts → 15-minute lockout (brute-force protection)
- **Body limit**: 16 KB max request size
- **Slowloris protection**: `ReadHeaderTimeout` configured on HTTP server
- **Graceful shutdown**: `SIGTERM` drains in-flight requests before exit

---

## RBAC

| Permission | Super Admin | Demo User |
|---|:---:|:---:|
| `apps:read` | ✅ | ✅ |
| `apps:write` | ✅ | ❌ |
| `otp:test` | ✅ | ✅ |
| `stats:read` | ✅ | ❌ |
| `logs:read` | ✅ | ❌ |
| `alerts:read` | ✅ | ❌ |
| `admin:write` | ✅ | ❌ |

**Default Demo credentials**: `demo@otp.local` / `Demo@123456` (read-only, cannot be changed)

---

## Delivery Providers

| Provider | Type | Failover Order |
|---|---|---|
| `fast2sms` | SMS (India) | Primary |
| `msg91` | SMS (India) | Fallback #1 |
| `resend` | Email | Primary |
| `smtp` | Email | Fallback #1 |

The failover chain uses a **circuit-breaker** pattern — if Fast2SMS fails 3 consecutive times, traffic shifts to MSG91 until Fast2SMS recovers.

---

## Admin Dashboard

A full React SPA served from `/admin/`:

- **Dashboard** — KPI cards, cURL quick-start, 3D Security Core (Three.js WebGL)
- **OTP Test Sandbox** — Unified 3-step Phone (SMS) & Email verification flow (Mock or Live physical-device delivery)
- **DB History & Logs** — Paginated SQLite/PostgreSQL audit history, channel/status/search filters, and CSV export
- **Apps & API Keys** — DB-persisted CRUD synced live with `/api/v1/otp/*`, one-time secret reveal, enable/disable, 2-step rotate
- **Alerts & Health** — Provider status, Prometheus alert rules, test alerts
- **Profile & Roles** — Permissions, change password, RBAC matrix

---

## Development

### Prerequisites

- Go 1.24+
- Node.js 22+ / npm
- Redis 7+ (e.g. `brew install redis`)

### Local Dev (Single Command)

```bash
brew services start redis
npm run dev        # Starts Go backend (:3000) + Vite React UI (:5173/admin/)
```

Or build and run production mode locally:

```bash
npm start          # Builds web/dist and starts Go server at http://localhost:3000/admin/
```

### Tests

```bash
go test -race -v ./...
```

All packages including `internal/admin`, `internal/security`, `internal/store/redis`, `internal/providers/failover`, and `internal/metrics` have full test coverage with the race detector.

### Linting

```bash
golangci-lint run
gofmt -l .
```

### Pre-commit Hooks

```bash
# Install lefthook (runs gofmt + tests on commit)
brew install lefthook
lefthook install
```

---

## Deployment

For full production deployment (VPS + Nginx + TLS + monitoring), see **[docs/operations/deployment-guide.md](docs/operations/deployment-guide.md)**.

Quick steps:
1. Set all secrets in `.env`
2. `cd deploy && docker compose up -d`
3. Configure Nginx with the provided `deploy/nginx/otp-service.conf`
4. `certbot --nginx -d otp.yourdomain.com`
5. Keep `/admin/*` blocked on the public Nginx vhost — access admin via SSH tunnel or Tailscale

---

## Documentation

| Doc | Description |
|---|---|
| [Project Overview](docs/overview/project-overview.md) | Vision, scope, fork delta from upstream |
| [Architecture](docs/architecture/architecture.md) | System design & component diagram |
| [Database Schema](docs/architecture/database-schema.md) | Postgres & Redis data model |
| [Redis Design](docs/architecture/redis-design.md) | Lua scripts, TTL strategy, key namespacing |
| [API Reference](docs/api/api-reference.md) | Full OTP API v1 documentation |
| [Admin Dashboard](docs/api/admin-dashboard.md) | Admin API & UI walkthrough |
| [Security Model](docs/security/security-model.md) | Threat model, crypto choices, rate limiting |
| [Delivery Adapters](docs/integrations/delivery-adapters.md) | SMS/Email provider configuration |
| [Configuration](docs/operations/configuration.md) | All config.toml & env vars reference |
| [Deployment Guide](docs/operations/deployment-guide.md) | Docker, Nginx, TLS, production checklist |
| [Development Guide](docs/operations/development-guide.md) | Local dev, testing, contributing |
| [Monitoring](docs/operations/monitoring.md) | Prometheus, Alertmanager, Grafana setup |
| [ADR Index](docs/adr/README.md) | Architecture Decision Records |

---

## Environment Variables

| Variable | Required | Description |
|---|:---:|---|
| `SERVER_PORT` | — | HTTP server port for Go backend, Vite proxy, &amp; Docker (default `3000`) |
| `VITE_PORT` | — | Vite dev server port (default `5173`) |
| `ADMIN_EMAIL` | ✅ | Super Admin login email |
| `ADMIN_PASSWORD` | ✅ | Super Admin password (12+ chars) |
| `ADMIN_SECRET` | ✅ | Session signing key (32+ bytes, random) |
| `AUDIT_PEPPER` | ✅ | HMAC pepper for identifier hashing |
| `API_KEY_PEPPER` | ✅ | HMAC pepper for API key signing |
| `REDIS_PASSWORD` | — | Redis AUTH password (recommended in prod) |
| `FAST2SMS_API_KEY` | — | Fast2SMS API key (SMS, India) |
| `MSG91_AUTH_KEY` | — | MSG91 auth key (SMS fallback) |
| `MSG91_TEMPLATE_ID` | — | MSG91 DLT-approved template ID |
| `MSG91_SENDER_ID` | — | MSG91 sender ID |
| `RESEND_API_KEY` | — | Resend.com API key (Email) |
| `EMAIL_FROM` | — | Sender email address |
| `TELEGRAM_BOT_TOKEN` | — | Telegram bot token for alerts |
| `TELEGRAM_CHAT_ID` | — | Telegram chat/channel ID for alerts |
| `AUDIT_DRIVER` | — | `sqlite` (default), `postgres`, or `none` |
| `SQLITE_PATH` | — | SQLite DB path (default `./data/otp_audit.db`) |
| `DATABASE_URL` | — | Postgres connection URL (required when `AUDIT_DRIVER=postgres`) |
| `ADMIN_DEV_PREVIEW` | — | `true` to return reset OTP in response (dev only!) |

---

## Roadmap

- [ ] WebAuthn / passkey support for Admin login
- [ ] WhatsApp OTP delivery (Kaleyra / Meta API)
- [ ] Multi-region Redis Sentinel / Cluster support
- [ ] Rate-limit dashboard in Admin UI
- [ ] Webhook push on OTP events (verified, failed, expired)
- [ ] Mobile-responsive Admin PWA

---

## Contributing

1. Fork the repo and create a feature branch
2. Run `go test -race ./...` — all tests must pass
3. Run `gofmt -l .` — no formatting diff allowed
4. Open a PR against `main`

---

## License

MIT — see [LICENSE](LICENSE).

**Upstream**: [`knadh/otpgateway`](https://github.com/knadh/otpgateway) (MIT)  
**Fork**: [`CVSCharan/otp-service`](https://github.com/CVSCharan/otp-service)
