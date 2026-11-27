# Changelog

All notable changes to **OTP Service** are documented here.

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).  
Versioning follows [Semantic Versioning](https://semver.org/).

---

## [Unreleased]

### Planned
- WebAuthn / passkey Admin login
- WhatsApp OTP delivery (Meta Cloud API)
- Multi-region Redis Sentinel / Cluster support
- Rate-limit dashboard in Admin UI
- Webhook push on OTP lifecycle events

---

## [1.1.0] — 2026-11-27

### Added
- **Persistent Audit Store Wiring (`cmd/otpgateway/main.go`):** Wired `AUDIT_DRIVER` (`sqlite` default with WAL mode, `postgres` via `DATABASE_URL`, or `none`) to `audit.NewSQLStore` with automatic SQLite parent directory creation.
- **Failed Sandbox Attempt Logging (`internal/admin/admin.go`):** `sandboxVerify` now records failed verification attempts (`INVALID_OTP`, `NOT_FOUND`, `MAX_ATTEMPTS`, `EXPIRED_OR_ALREADY_USED`) in `AuditLog` with channel and error details.
- **Vite Local Dev Proxy (`web/vite.config.ts`):** Proxies `/admin/api` and `/api` to `http://localhost:3000` for hot-reload development.
- **Dynamic App Persistence & V1 Sync (`internal/audit/sqlstore.go`, `internal/admin/admin.go`, `cmd/otpgateway/v1_handlers.go`):** Persisted client apps in `otp_apps` table and synced Admin UI app creation, disable/enable, and secret rotation immediately with `/api/v1/otp/*`.
- **DB History & Paginated Audit Logs (`internal/audit/`, `web/src/App.tsx`):** Added `QueryLogs` for SQLite/PostgreSQL with pagination (`limit`, `offset`, `total`), storage source badge, channel/status/search filters, and **Export CSV**.
- **90-Day Retention Pruner (`cmd/otpgateway/main.go`):** Wired `audit.StartRetentionPruner` to automatically prune audit logs older than 90 days.
- **MERN-Style Dev & Start Scripts (`package.json`, `scripts/dev.sh`):** Added `npm run dev`, `npm start`, `npm test`, and `npm run build` for native local development without Docker Desktop.
- **Liveness & Readiness Probes (`cmd/otpgateway/main.go`):** Added `GET /live` (`uptime_seconds`) and `GET /ready` (Redis + Audit DB connectivity checks).
- **Structured Access Logging (`cmd/otpgateway/v1_handlers.go`):** Added `accessLogMiddleware` emitting `method`, `path`, `status`, `duration_ms`, and `request_id` via `slog`.
- **15-Minute Secret Rotation Grace Window (`internal/admin/admin.go`, `v1_handlers.go`):** Rotating an app API key retains the previous digest for 900s (`graceWindowSeconds: 900`) to prevent `401` errors during rolling client deploys.
- **Prometheus Cardinality Guard (`internal/metrics/metrics.go`):** Capped unique series per metric at 500 with `_overflow` aggregation.
- **Dynamic `.env` Port Sync:** Wired `SERVER_PORT` and `VITE_PORT` across `cmd/otpgateway/main.go`, `web/vite.config.ts`, `scripts/dev.sh`, `deploy/docker-compose.yml`, and `.env.example`.

### Fixed
- **Prometheus Scrape Target (`deploy/prometheus.yml`):** Fixed target port from `9090` to `3000` (matching `/metrics` server port).
- **V1 Verify Audit Logging (`cmd/otpgateway/v1_handlers.go`):** Added `SentAt: now` on `StatusVerified` and logged failed verification attempts (`INVALID`, `NOT_FOUND`, `MAX_ATTEMPTS`, `EXPIRED_OR_ALREADY_USED`).
- **IP Rate-Limit Key (`cmd/otpgateway/v1_handlers.go`):** Stripped ephemeral TCP port via `net.SplitHostPort` when `X-Real-IP` is absent.
- **Case-Insensitive DB Search (`internal/audit/sqlstore.go`):** Used `LOWER(...) LIKE LOWER(?)` for consistent SQLite and PostgreSQL search behavior.

### Changed
- **Admin Credentials Hardening (`internal/admin/admin.go`):** Removed silent default credentials (`admin@otp.local` / `Admin@123456`); startup now panics if `ADMIN_SECRET` is set without `ADMIN_EMAIL` and a 12+ character `ADMIN_PASSWORD`.
- **Redis Connection Pooling (`internal/store/redis/redis.go`):** Wired `MaxActive` → `PoolSize` and `MaxIdle` → `MinIdleConns` and documented pool settings in `config.sample.toml`.
- **Fast2SMS Header Auth & Error Parsing (`internal/providers/fast2sms/fast2sms.go`):** Switched from `GET` with `authorization` query param to `POST` with `Authorization` header, added `route=q` (non-DLT quick testing) support, and parsed JSON error responses (`return: false`, `message`).
- **Admin UI Card & Table Revisions (`web/src/App.tsx`):**
  - **OTP Test Sandbox:** Unified single-page 3-step verification flow (Enter Phone/Email → Send → Enter 6-digit OTP manually → Verify), live TTL countdown, and live delivery error banner.
  - **Audit Logs:** Added 4 KPI summary cards, search bar, Channel/Date/Details columns, and responsive mobile card layout.
  - **Apps & API Keys:** Replaced table with App Cards grid and inline 2-step Rotate Key confirmation.
  - **Alerts & Health:** Added status badges (`Healthy`, `Live`/`Mock`, `Active`/`Optional`), Refresh button, and mobile rule cards.
- **Docker & Redis Reliability:** Enabled `CGO_ENABLED=1` (`gcc musl-dev`) in `Dockerfile` for `go-sqlite3`, and added `--stop-writes-on-bgsave-error no` to Redis in `deploy/docker-compose.yml`.

---

## [1.0.0] — 2026-11-26

Initial production release of the self-hosted **OTP Service**, forked from [`knadh/otpgateway`](https://github.com/knadh/otpgateway).

### Added

#### Security Layer
- Atomic Redis Lua scripts for OTP verify (`verify_begin.lua`) and rate-limiting (`ratelimit.lua`) — eliminates TOCTOU race conditions
- bcrypt OTP hashing (cost=10) — OTPs never stored in plaintext
- HMAC-SHA256 API-key authentication with `API_KEY_PEPPER` — prevents CPU DoS from per-request bcrypt
- Identifier (phone/email) stored as `HMAC-SHA256(AUDIT_PEPPER + id)` — no PII in audit logs
- 5-attempt login lockout (15-minute cooldown) — brute-force protection
- Session version revocation on password change — invalidates all existing sessions atomically
- 16 KB max request body limit + `ReadHeaderTimeout` Slowloris protection
- Country allowlist (`ALLOWED_COUNTRIES=IN`) validation on OTP send
- Graceful `SIGTERM` shutdown draining in-flight requests

#### OTP API (V1)
- `POST /api/v1/otp/send` — Generate & send OTP via configured provider
- `POST /api/v1/otp/verify` — Verify OTP (atomic single-use Lua check)
- `POST /api/v1/otp/resend` — Resend OTP (max 2 resends, attempt counter preserved)
- `GET /api/health` — Health check endpoint

#### Admin Control Plane
- Full RBAC with two built-in roles: **Super Admin** (all permissions) and **Demo** (read + sandbox)
- `POST /admin/auth/login` — HttpOnly signed session cookie
- `POST /admin/auth/logout` — Session revocation
- `GET /admin/me` — Current user info & permissions
- `PUT /admin/password` — Password change (Super Admin only, revokes all sessions)
- `POST /admin/forgot` / `POST /admin/reset` — Forgot password OTP flow (dev-preview mode via `ADMIN_DEV_PREVIEW=true`)
- `/admin/apps` — Full CRUD for app namespaces + API key rotation
- `/admin/sandbox/send` + `/admin/sandbox/verify` — Test sandbox (Demo user permitted)
- `/admin/stats` — Usage statistics
- `/admin/logs` — Filterable audit log (200-event ring buffer)
- `/admin/alerts` + `/admin/alerts/test` — Alert rules & test trigger

#### Delivery Providers
- **Fast2SMS** adapter (SMS, India) — primary
- **MSG91** adapter (SMS, India) — circuit-breaker fallback
- **Resend** adapter (Email) — primary
- Circuit-breaker failover chain: 3 consecutive failures trips to fallback provider

#### Admin Dashboard (React SPA)
- Full 6-page SPA served from `/admin/`:
  - **Dashboard** — KPI cards, cURL quick-start, 3D Security Core
  - **OTP Test Sandbox** — Live send/verify without real delivery
  - **Audit Logs** — Filterable, PII-safe event table
  - **Apps & API Keys** — CRUD, one-time secret reveal, enable/disable, rotate
  - **Alerts & Health** — Provider status, alert rules, test alert
  - **Profile & Roles** — Permissions, change password, RBAC matrix
- Three.js 3D Security Core: rotating icosahedron + octahedron + orbital ring + 140 particle data-packets on Login and Dashboard pages
- Floating deck sidebar (`rounded-2xl`, `backdrop-blur-xl`, `shadow-lg`)
- Persistent Light/Dark theme toggle (`localStorage`, respects `prefers-color-scheme`)
- WCAG 2.1 AA accessibility (`aria-current`, `aria-label`, keyboard navigation)
- `prefers-reduced-motion` aware Three.js animation

#### Observability
- Prometheus metrics registry (`internal/metrics`)
- Alertmanager rules (`deploy/alerts.yml`) with Telegram alert channel
- Grafana dashboard (via Docker Compose monitoring profile)
- Structured `log/slog` PII-redacted audit logger with panic recovery
- Async audit logger with 200-event ring buffer (`Recent(limit int)`)
- Optional Postgres audit store (`AUDIT_DRIVER=postgres`)

#### Infrastructure
- 3-stage Docker build: `node:22-alpine` → `golang:1.24-alpine` → `alpine:3.21` (non-root `otpuser` uid=10001)
- `.dockerignore` preventing `.env`, `.git`, `config.toml` from leaking into build context
- Docker Compose with Redis (no host port binding), otp-service, and optional monitoring profile
- Nginx reverse proxy config (`deploy/nginx/otp-service.conf`)
- GitHub Actions CI: Go tests + race detector + golangci-lint + govulncheck + Docker build
- `lefthook` pre-commit hooks (gofmt, govulncheck)
- SQL migrations: `000001_create_apps`, `000002_create_otp_logs`
- 6 Architecture Decision Records (ADR-001 through ADR-006)

### Changed
- Replaced upstream `knadh/otpgateway` README with full project-specific documentation
- `config.toml` Redis `host` changed from `localhost` to `redis` (Docker service name)
- Removed host-side Redis `6379:6379` port binding to avoid Mac port conflicts

### Fixed
- `HSet` multi-field not supported in miniredis v2.5.0 → changed to `HMSet`
- `@types/react-dom@^18.3.10` ETARGET in Docker npm install → fixed to `^18.3.0`
- Docker build: `COPY otpgateway .` binary not found → replaced with 3-stage multi-stage build
- `audit.AsyncLogger` missing `Recent()` method → added ring buffer implementation
- `main.go` admin sandbox not passing `AuditLog` → added `AuditLog: auditLogger` to `SandboxDeps`

---

## Security Policy

To report a security vulnerability, please email the maintainer directly (do not open a public issue).  
See [security/security-model.md](security/security-model.md) for the full threat model.

---

[Unreleased]: https://github.com/CVSCharan/otp-service/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/CVSCharan/otp-service/releases/tag/v1.0.0
