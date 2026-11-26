# Admin Dashboard Plan

> A lightweight, embedded control plane inside the `otp-service` repo for managing apps, API keys, delivery providers, rate-limit overrides, and OTP audit logs — without SSHing into the server.

---

## Is It Mandatory on Day 1?

| Capability | Without Dashboard (Phase 1) | With Admin Dashboard (Phase 2) |
|---|---|---|
| Add / revoke / rotate app keys | Edit `config.toml` or `curl` Admin API | 1-click UI (shows new secret once) |
| View OTP send/verify/fail logs | SQL query on SQLite/Postgres | Searchable table (masked/hashed IDs) |
| Switch primary/fallback SMS provider | Edit `.env` + restart | Live toggle (e.g. Fast2SMS ↔ MSG91) |
| Rate-limit overrides | SQL insert | UI form per namespace |
| Live health & metrics | Grafana / UptimeRobot | Embedded summary cards |

**Recommendation:** Build the **Admin REST API** in Phase 1/2 so `curl`/scripts work immediately, then layer the **Admin UI** on top in the same repo.

---

## Architecture (Same Repo, Zero Extra Hosting Cost)

The Admin UI lives in `/web` inside the **single `otp-service` repo** and is compiled into static files embedded directly into the Go binary via `embed.FS`.

```
otp-service/
├── cmd/otpgateway/
├── internal/
│   └── admin/             # Admin REST API handlers (/admin/api/v1/*)
└── web/                   # Lightweight SPA (Vite + React/Preact or HTMX)
    └── dist/              # Embedded into Go binary at build time (embed.FS)
```

- **Repos needed:** Still **1 repo**
- **Extra containers:** **0** (served by the Go binary)
- **Extra RAM:** **< 5 MB** (static assets in binary)

---

## Core Features

### 1. App & API Key Management
- Create new app (`namespace`, `name`, `allowed_channels`)
- **One-time secret reveal** on creation (only `HMAC-SHA256` hash is stored)
- **Rotate secret** (generates new 256-bit secret, invalidates old immediately)
- **Enable / Disable** an app (`is_active` toggle) without deleting audit history

### 2. Audit Log & Delivery Inspector
- Filter `otp_logs` by `namespace`, `channel`, `status` (`sent`, `verified`, `failed`, `max_attempts`), and time range
- Displays `otp_id`, `identifier_hash` (never raw phone/email), `provider`, `provider_msg_id`, `error_message`, `attempts`, and latency
- Useful for debugging *"Why didn't user X get their SMS?"*

### 3. Provider & Failover Controls
- View health & circuit-breaker state of **Email** (Resend / ZeptoMail / SMTP) and **SMS** (Fast2SMS / MSG91)
- Trigger a **test OTP** to your own admin email/phone
- Manually flip primary ↔ fallback SMS provider if a vendor degrades

### 4. Rate Limit & Country Allowlist Controls
- View current limits (`max_sends_per_hour`, `max_attempts`, `resend_cooldown_seconds`)
- Add/remove `rate_limit_overrides` per namespace (e.g. higher limit for QA/testing)
- Manage `allowed_countries` (`["IN"]`) to block international SMS pumping

---

## Admin API Endpoints

All endpoints require admin authentication and are **never** exposed on the public `/api/v1/otp/*` path.

| Method | Endpoint | Description |
|---|---|---|
| `POST` | `/admin/api/v1/login` | Exchange admin credentials + TOTP for HTTP-only session cookie |
| `GET` | `/admin/api/v1/stats` | 24h send/verify/fail counts by app & channel |
| `GET` | `/admin/api/v1/apps` | List registered apps (hashes hidden) |
| `POST` | `/admin/api/v1/apps` | Create app → returns raw `secret` **once** |
| `PATCH` | `/admin/api/v1/apps/:namespace` | Toggle `is_active` or `allowed_channels` |
| `POST` | `/admin/api/v1/apps/:namespace/rotate` | Rotate app secret → returns new `secret` **once** |
| `GET` | `/admin/api/v1/logs` | Paginated `otp_logs` query |
| `GET` | `/admin/api/v1/providers` | Provider status + circuit breaker state |
| `POST` | `/admin/api/v1/providers/test` | Send a test OTP |

---

## Security Model (Critical)

An admin dashboard that controls all OTPs is a **high-value target**. Never expose it directly to the public internet without strong protection:

1. **Network Isolation (Pick One):**
   - **Option A (Recommended, ₹0):** Bind admin server to `127.0.0.1:3002` (not proxied by public Nginx). Access via **SSH tunnel** or **Tailscale** VPN.
   - **Option B (₹0):** Expose `admin-otp.yourdomain.com` behind **Cloudflare Zero Trust (Access)** (free for up to 50 users — requires Google/GitHub SSO before even reaching your server).
2. **Authentication:**
   - Admin password hashed with `bcrypt` + **mandatory TOTP (Google Authenticator)**
   - Signed, `HttpOnly`, `Secure`, `SameSite=Strict` session cookie (15-min idle timeout)
3. **Strict RBAC / Separation:**
   - Public API (`otp.yourdomain.com`) only proxies `/api/v1/otp/*` and `/health`
   - `/admin/*` returns `404` on the public Nginx server block
4. **No Raw PII or OTPs:**
   - The dashboard never displays raw phone numbers, emails, or OTP codes
   - App secrets are displayed **once** at creation/rotation and never retrievable again
