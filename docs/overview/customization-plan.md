# Customization Plan

This document tracks all additions and modifications made on top of the upstream `knadh/otpgateway` fork. It serves as the authoritative diff record between upstream and our implementation.

---

## Base Upstream Project

| Item | Value |
|---|---|
| **Project** | `knadh/otpgateway` |
| **URL** | https://github.com/knadh/otpgateway |
| **Language** | Go |
| **License** | MIT |
| **Last synced upstream commit** | TBD (populate after fork) |

---

## What We Keep From Upstream (Unchanged)

| Component | Location | Notes |
|---|---|---|
| Core OTP generation logic | `internal/otpgateway/` | `crypto/rand` based — solid |
| Multi-namespace auth system | `internal/otpgateway/` | Namespace + Basic Auth model |
| Provider interface definition | `internal/providers/` | We only add new providers |
| TOML config system (`koanf`) | `config/` | We extend it |
| JavaScript modal widget | `static/` | Drop-in for frontend apps |
| Built-in web UI | `static/` | For quick testing |
| HTTP router | `cmd/otpgateway/main.go` | We add new routes |

---

## What We Add / Modify

### 1. Harden & Extend Redis Storage Backend

**Status:** Planned — Week 1

**Why:** Upstream `knadh/otpgateway` v3 already includes both an in-memory store and a `[store.redis]` backend (`internal/store/`). However, we extend it for our production requirements:
- Store OTP codes as **bcrypt hashes** instead of plaintext
- Use an **atomic Redis Lua script** for per-identifier and per-IP rate limiting (prevents race conditions and TTL-reset bugs)
- Add resend cooldown locks using Redis `SET NX EX`

**Files modified/created:**
```
internal/store/redis/store.go
internal/store/redis/ratelimit.lua
internal/store/redis/store_test.go
```

---

### 2. Tiered Audit Logger (`none` | `sqlite` | `postgres`)

**Status:** Planned — Week 1

**Why:** Upstream has no persistent audit trail. We add a pluggable `AuditStore` interface supporting SQLite (zero-ops single VPS) and PostgreSQL (multi-instance production), or `none` for ultra-lean setups.

**Changes:**
- Create `internal/audit/` package
- Async audit writer (non-blocking — doesn't slow down OTP flow)
- Tables: `apps`, `otp_logs` (see [`database-schema.md`](./database-schema.md))
- Database migrations in `migrations/`

**Files created:**
```
internal/audit/logger.go
internal/audit/logger_test.go
migrations/000001_create_apps.up.sql
migrations/000001_create_apps.down.sql
migrations/000002_create_otp_logs.up.sql
migrations/000002_create_otp_logs.down.sql
```

**Key design:** Audit writes are fire-and-forget (via a goroutine channel). OTP send/verify latency is unaffected by DB write speed.

---

### 3. Indian SMS Provider Adapters

**Status:** Planned — Week 2

**Why:** Upstream ships with generic SMS provider stubs. We need DLT-compliant Indian providers.

**Providers to add:**

| Provider | Priority | Status |
|---|---|---|
| Fast2SMS | P1 | Planned |
| MSG91 | P2 | Planned |
| Textlocal | P3 | Backlog |

**Files created:**
```
internal/providers/sms/fast2sms/provider.go
internal/providers/sms/fast2sms/provider_test.go
internal/providers/sms/msg91/provider.go
internal/providers/sms/msg91/provider_test.go
```

**Provider interface:** See [`delivery-adapters.md`](./delivery-adapters.md)

---

### 4. Prometheus Metrics

**Status:** Planned — Week 2

**Why:** Upstream has no observability. We need metrics to detect anomalies (OTP flooding, delivery failures).

**Metrics added:**

| Metric | Type | Labels |
|---|---|---|
| `otp_sends_total` | Counter | `namespace`, `channel`, `status` |
| `otp_verifications_total` | Counter | `namespace`, `channel`, `result` |
| `otp_delivery_duration_seconds` | Histogram | `namespace`, `channel`, `provider` |
| `otp_active_tokens` | Gauge | `namespace` |
| `otp_rate_limit_hits_total` | Counter | `namespace` |

**Files created:**
```
internal/metrics/metrics.go
config/prometheus.yml
config/grafana-dashboard.json
```

**Endpoint:** `GET /metrics` (Prometheus exposition format)

---

### 5. Docker Compose Production Setup

**Status:** Planned — Week 2

**Why:** Upstream provides no Docker Compose file.

**Files created:**
```
docker/Dockerfile
docker/docker-compose.yml          # Production
docker/docker-compose.dev.yml      # Development (Redis + Postgres only)
.dockerignore
```

**Services in compose:** `otp-service`, `redis`, `postgres`, `prometheus` (profile: monitoring), `grafana` (profile: monitoring)

---

### 6. API Response Envelope Standardization

**Status:** Planned — Week 1

**Why:** Upstream returns inconsistent response shapes. We standardize to a uniform JSON envelope.

**Before (upstream):**
```json
{ "otpId": "abc" }  // success
"invalid request"   // error (plain string!)
```

**After (ours):**
```json
{ "success": true, "otpId": "abc" }              // success
{ "success": false, "error": "VALIDATION_ERROR", "message": "identifier is required" } // error
```

**Files modified:**
```
internal/handlers/handlers.go     # Response helpers added
```

---

### 7. Identifier Privacy (Keyed HMAC-SHA256 Before Logging)

**Status:** Planned — Week 1

**Why:** Upstream may log raw phone numbers/emails. We normalize (E.164 / lowercase) and hash with `HMAC-SHA256(identifier, AUDIT_PEPPER)` before writing to SQLite/PostgreSQL. Raw values only exist in Redis (deleted on expiry or verify).

---

### 8. Admin HTTP API for App Management

**Status:** Planned — Week 3

**Why:** Upstream requires restarting the service to add/update apps. We add a live admin API.

**Endpoints added:**

| Method | Path | Description |
|---|---|---|
| `GET` | `/admin/apps` | List all apps |
| `POST` | `/admin/apps` | Create a new app |
| `PUT` | `/admin/apps/:namespace` | Update app settings |
| `DELETE` | `/admin/apps/:namespace` | Deactivate an app |

**Auth:** Separate admin secret (`ADMIN_SECRET` env var) via `X-Admin-Key` header.

---

## Upstream Sync Policy

| Scenario | Action |
|---|---|
| Upstream fixes a security bug | Cherry-pick the commit immediately |
| Upstream adds a feature we don't need | Ignore (we maintain a minimal delta) |
| Upstream changes the Store interface | Update our Redis adapter accordingly |
| Upstream is abandoned | No action needed — we own the fork |

---

## Customization Effort Summary

| Customization | Effort | Week |
|---|---|---|
| Redis storage backend | 4–6 hrs | 1 |
| PostgreSQL audit logger | 3–4 hrs | 1 |
| Response envelope standardization | 1–2 hrs | 1 |
| Identifier privacy hashing | 1 hr | 1 |
| Fast2SMS SMS adapter | 2–3 hrs | 2 |
| MSG91 SMS adapter | 1–2 hrs | 2 |
| Prometheus metrics | 2–3 hrs | 2 |
| Docker Compose setup | 2–3 hrs | 2 |
| Admin app management API | 3–4 hrs | 3 |
| Nginx + TLS config | 1–2 hrs | 3 |
| Grafana dashboard | 1–2 hrs | 3 |
| **Total** | **~22–34 hrs** | **3 weeks** |
