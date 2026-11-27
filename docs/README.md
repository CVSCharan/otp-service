# `otp-service` Documentation

Centralized documentation for the self-hosted **OTP Service** (Go microservice forked from `knadh/otpgateway`).

---

## Folder Structure

```
docs/
├── README.md                  # Index & Revision/Decision Timeline
├── CHANGELOG.md               # Release & change history
├── overview/                  # Vision, scope, and fork delta
│   ├── project-overview.md
│   ├── customization-plan.md
│   └── assessment-report.md
├── architecture/              # System design, DB, and Redis internals
│   ├── architecture.md
│   ├── database-schema.md
│   └── redis-design.md
├── api/                       # Public OTP API & Admin Control Plane
│   ├── api-reference.md
│   └── admin-dashboard.md
├── security/                  # Threat model, crypto, rate limiting
│   └── security-model.md
├── integrations/              # Email, SMS, WhatsApp, Telegram adapters
│   └── delivery-adapters.md
├── operations/                # Config, Docker/Nginx, dev workflow, alerts
│   ├── configuration.md
│   ├── deployment-guide.md
│   ├── development-guide.md
│   └── monitoring.md
└── adr/                       # Architecture Decision Records
    ├── README.md
    ├── adr-001-fork-otpgateway.md
    ├── adr-002-redis-otp-store.md
    ├── adr-003-bcrypt-otp-hashing.md
    ├── adr-004-postgres-audit-log.md
    ├── adr-005-identifier-hashing.md
    └── adr-006-runtime-go-vs-node-bun.md
```

---

## Revision & Decision Timeline

| Date | Revision | Summary of Decisions & Changes |
|---|---|---|
| **2026-11-26** | **v1.0 — Initial Blueprint** | Created initial 12 core docs + 5 ADRs (`kebab-case.md`). Selected **`knadh/otpgateway` (Go)** over building from scratch or heavy IAMs (Logto, SuperTokens, privacyIDEA). |
| **2026-11-26** | **v1.1 — Architecture & Security Audit** | Corrected upstream Redis facts (`otpgateway` v3 already includes `[store.redis]`). Removed Node.js leaks (BullMQ/Pino) in favor of synchronous Go delivery + `log/slog`. Replaced per-request `bcrypt` API auth with `HMAC-SHA256` (`API_KEY_PEPPER`) to prevent CPU DoS. Added `AUDIT_PEPPER` for phone hashes, atomic Redis Lua rate limits, country allowlist (`IN`), and fixed Nginx `limit_req_zone` + Docker Prometheus `0.0.0.0:9090` binding. |
| **2026-11-26** | **v1.2 — OWASP / Concurrency Audit** | Eliminated TOCTOU & replay race conditions on `/verify` using atomic Redis Lua attempt reservation + `DEL == 1` single-use check. Preserved `attempts` across `/resend` (max 2 resends). Expanded OTP keyspace to full `000000–999999`, mandated 128-bit `otpId`, added 16 KB body limit, Slowloris `ReadHeaderTimeout`, and graceful `SIGTERM` shutdown. |
| **2026-11-26** | **v1.3 — Observability & HA Hardening** | Fixed `HighDeliveryFailureRate` PromQL `sum by (namespace, channel)` aggregation bug and `otp_active_tokens` non-blocking `SCAN` rule. Added Alertmanager Telegram config, `slog` PII redaction, panic recovery, Fast2SMS → MSG91 circuit-breaker failover, and `lefthook` + `gitleaks` + `govulncheck` + CI. |
| **2026-11-26** | **v1.4 — Runtime, Channels & Longevity** | Recorded **ADR-006** locking **Go** over Node.js 22 LTS & Bun. Added HTTP Email APIs (Resend, ZeptoMail, AWS SES) over raw SMTP/EmailJS, phased channel roadmap (Phase 1: Email + SMS → Phase 2: WhatsApp + Telegram; excluded iMessage), Docker log rotation, and 90-day audit log pruning. |
| **2026-11-26** | **v1.5 — Admin Dashboard & Repo Scaffold** | Added `admin-dashboard.md` (embedded `/web` UI via `embed.FS`, isolated behind Tailscale/SSH/Cloudflare Zero Trust + TOTP). Cloned `knadh/otpgateway` into `otp-service/`, added Go standard folders, and organized `docs/` into domain subfolders. |
| **2026-11-26** | **v1.6 — Full Feature Delivery & GitHub Push** | Shipped React 18 + shadcn/ui Admin SPA (6 pages), Three.js 3D Security Core, floating deck sidebar, Forgot Password flow. 3-stage Docker build, .dockerignore, Docker Compose port-conflict fix. All go test -race ./... pass. Code pushed to CVSCharan/otp-service (commit ddff332). |
| **2026-11-26** | **v1.7 — README Overhaul, CI Hardening & CHANGELOG** | Replaced upstream knadh/otpgateway README with full project-specific README (architecture, API reference, RBAC, env vars, roadmap). Added CHANGELOG.md. Updated CI: GHCR publish-image job, explicit permissions block, compliance with GitHub App installation token format change (stateless ghs_... tokens up to ~520 chars — no hardcoded lengths). |
| **2026-11-27** | **v1.8 — Phase 1 Prod Hardening & Admin UI Card Revisions** | Enforced explicit `ADMIN_EMAIL`/`ADMIN_PASSWORD` (min 12 chars) when `ADMIN_SECRET` is set. Wired persistent `sqlite`/`postgres` audit store in `main.go` (WAL mode + CGO enabled in `Dockerfile`), Redis `PoolSize`/`MinIdleConns`, and Fast2SMS `POST` header auth. Added failed-attempt audit logging in Sandbox, Vite dev proxy, Admin UI card/table revisions (Sandbox result cards + countdown, Logs 4 KPI cards + search + mobile cards, Apps card grid + 2-step rotate confirm, Alerts health badges), and Redis `--stop-writes-on-bgsave-error no`. |
| **2026-11-28** | **v1.9 — Dynamic App Sync, DB History & Native Dev Scripts** | Persisted client apps in `otp_apps` (`SQLStore`) and synced Admin UI create/disable/rotate directly to `/api/v1/otp/*` (`LookupSecretHash`). Added paginated DB log querying (`QueryLogs`) with `DB History & Logs` UI (channel/status/search filters, Previous/Next pagination, CSV export). Added Fast2SMS `route=q` + JSON response error parsing, 90-day `StartRetentionPruner`, single-flow 3-step OTP Sandbox, and MERN-style root `package.json` + `scripts/dev.sh`. |
| **2026-11-28** | **v1.10 — Phase 2 Observability, Probes & Dynamic Ports** | Added `/live` & `/ready` probes, structured JSON `accessLogMiddleware`, 15-minute secret rotation grace window (`LookupSecretHashes`), Prometheus 500-series cardinality guard, case-insensitive DB log search (`LOWER`), `prometheus.yml` port `3000` fix, V1 verify `SentAt` + failed-attempt audit logs, `net.SplitHostPort` IP rate-limit key, and `.env`-driven `SERVER_PORT` / `VITE_PORT` across Go, Vite, `scripts/dev.sh`, and Docker Compose. |
