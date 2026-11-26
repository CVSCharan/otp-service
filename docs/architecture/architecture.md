# Architecture

## System Overview

The OTP Service is a **single-process Go microservice** that sits between your client apps and delivery channels (email, SMS). It is stateless at the application layer — runtime OTP state lives in Redis, and optional persistent audit logs/app credentials live in SQLite (Phase 1) or PostgreSQL (Phase 2+).

---

## Component Diagram

```
┌──────────────────────────────────────────────────────────────────┐
│                        CLIENT APPS                               │
│                                                                  │
│   App A (mobile)      App B (web)       App C (admin)            │
│   namespace: app-a    namespace: app-b  namespace: app-c         │
└──────────┬────────────────┬────────────────────┬─────────────────┘
           │                │                    │
           │  HTTPS  POST /api/v1/otp/send       │
           │  Header: Authorization: Basic <b64> │
           ▼                ▼                    ▼
┌──────────────────────────────────────────────────────────────────┐
│                    NGINX (Reverse Proxy + TLS)                   │
│                   https://otp.yourdomain.com                     │
└──────────────────────────┬───────────────────────────────────────┘
                           │  HTTP  :3000
                           ▼
┌──────────────────────────────────────────────────────────────────┐
│                    OTP GATEWAY SERVICE (Go)                      │
│                                                                  │
│  ┌─────────────────────────────────────────────────────────┐     │
│  │                     HTTP Router                         │     │
│  │  POST /api/v1/otp/send                                  │     │
│  │  POST /api/v1/otp/verify                                │     │
│  │  POST /api/v1/otp/resend                                │     │
│  │  GET  /health                                           │     │
│  │  GET  /metrics   (Prometheus)                           │     │
│  └───────────────────────┬─────────────────────────────────┘     │
│                          │                                       │
│  ┌────────────────────────▼──────────────────────────────────┐   │
│  │                   Core OTP Engine                         │   │
│  │                                                           │   │
│  │  ┌──────────────┐  ┌─────────────┐  ┌────────────────┐    │   │
│  │  │ Auth Check   │  │ Rate Limiter│  │  OTP Generator │    │   │
│  │  │ (namespace   │  │ (per ident  │  │  (crypto/rand  │    │   │
│  │  │  + secret)   │  │  per hour)  │  │   6 digits)    │    │   │
│  │  └──────────────┘  └─────────────┘  └────────────────┘    │   │
│  │                                                           │   │
│  │  ┌──────────────┐  ┌─────────────┐  ┌────────────────┐    │   │
│  │  │ OTP Hasher   │  │ Expiry Mgr  │  │ Attempt Tracker│    │   │
│  │  │ (bcrypt      │  │ (TTL-based) │  │ (atomic Lua,   │    │   │
│  │  │  cost=10)    │  │             │  │  max 5 tries)  │    │   │
│  │  └──────────────┘  └─────────────┘  └────────────────┘    │   │
│  └───────────────────────────────────────────────────────────┘   │
│                          │                                       │
│           ┌──────────────┼─────────────────┐                     │
│           ▼              ▼                 ▼                     │
│  ┌──────────────┐ ┌───────────┐  ┌───────────────────┐           │
│  │ Redis Store  │ │ AuditStore│  │  Delivery Layer   │           │
│  │              │ │ (None /   │  │                   │           │
│  │ otp:token:*  │ │  SQLite / │  │  ┌─────────────┐  │           │
│  │ otp:rate:*   │ │  Postgres)│  │  │ Email (SMTP)│  │           │
│  │ otp:resend:* │ │           │  │  └─────────────┘  │           │
│  │ otp:iprate:* │ │ otp_logs  │  │  ┌─────────────┐  │           │
│  └──────────────┘ │ apps      │  │  │ SMS adapter │  │           │
│                   └───────────┘  │  │ (Fast2SMS / │  │           │
│                                  │  │  MSG91)     │  │           │
│                                  │  └─────────────┘  │           │
│                                  └───────────────────┘           │
└──────────────────────────────────────────────────────────────────┘
```

---

## Data Flow: Send OTP

```
Client App
    │
    │  POST /api/v1/otp/send
    │  Authorization: Basic base64(namespace:secret)
    │  Body: { identifier, channel, purpose }
    │
    ▼
[1] Auth & Request Guard Middleware
    │  Enforce 16 KB max body size & X-Request-ID
    │  Validate namespace + secret via HMAC-SHA256 + constant-time compare (cached)
    │  Reject with 401 if invalid
    ▼
[2] Rate Limiter & Country Allowlist
    │  Check Redis (atomic Lua): otp:iprate:{ip} & otp:rate:{ns}:{idHash}
    │  Validate phone against allowed_countries (anti-SMS pumping)
    │  If limit exceeded → reject 429
    ▼
[3] OTP Generator
    │  crypto/rand → 6-digit code (000000–999999) + 128-bit otpId
    │  Hash OTP with bcrypt (cost=10)
    ▼
[4] Redis Write
    │  HSET otp:token:{otpId} → { hash, identifier, channel, purpose, namespace, attempts: 0 }
    │  EXPIRE otp:token:{otpId} 300 (5 minutes)
    ▼
[5] Synchronous Delivery Adapter (5s timeout + up to 2 retries)
    │  Select adapter: Email | SMS
    │  Send OTP code to identifier
    │  On failure → delete token from Redis, log "failed", return 503
    ▼
[6] Async Audit Log (non-blocking Go channel)
    │  INSERT into otp_logs (identifier_hash = HMAC-SHA256, status = "sent")
    ▼
[7] Response to Client
    └─ { success: true, otpId, expiresIn: 300, retryAfter: 60 }
```

---

## Data Flow: Verify OTP

```
Client App
    │
    │  POST /api/v1/otp/verify
    │  Authorization: Basic base64(namespace:secret)
    │  Body: { otpId, otp }
    │
    ▼
[1] Auth Middleware (HMAC-SHA256 + constant-time compare)
    ▼
[2] Atomic Redis Lua Script (Reserve Attempt — prevents TOCTOU race condition)
    │  Read otp:token:{otpId}; if missing → { valid: false, error: "EXPIRED_OR_NOT_FOUND" }
    │  Verify stored namespace == caller namespace (prevents cross-app OTP reuse)
    │  Atomically HINCRBY attempts +1 BEFORE bcrypt check:
    │    If attempts > 5 → DEL otp:token:{otpId}, log "max_attempts"
    │                   → { valid: false, error: "MAX_ATTEMPTS_REACHED" }
    ▼
[3] Hash Compare
    │  bcrypt.CompareHashAndPassword(storedHash, submittedOTP)
    │  If mismatch → { valid: false, error: "INVALID" }
    ▼
[4] Atomic Single-Use Consume (prevents concurrent replay)
    │  DEL otp:token:{otpId} and check deleted_count == 1
    │  If deleted_count == 0 → { valid: false, error: "EXPIRED_OR_ALREADY_USED" }
    │  Async audit log: UPDATE otp_logs (status: "verified", verifiedAt: now)
    ▼
[5] Response
    └─ { success: true, valid: true, identifier, purpose }
```

---

## Component Responsibilities

| Component | Technology | Responsibility |
|---|---|---|
| **HTTP Server** | Go net/http (chi router) | Routing, middleware, request parsing |
| **Auth Middleware** | Go | Validate namespace + secret per request |
| **Rate Limiter** | Redis (sliding window) | Throttle send attempts per identifier |
| **OTP Engine** | Go `crypto/rand` | Secure random OTP generation |
| **OTP Store** | Redis | Short-lived token storage with TTL |
| **Delivery Layer** | Go interfaces | Email + SMS provider abstraction |
| **Audit Logger** | `AuditStore` (`none` / SQLite / Postgres) | Persistent log of all OTP events |
| **Metrics** | Prometheus | Counters, histograms for observability |
| **Reverse Proxy** | Nginx | TLS termination, rate limiting at edge |

---

## Deployment Architecture

```
Internet
    │
    ▼
[Nginx: 443 HTTPS]  ←── TLS cert (Let's Encrypt / Certbot)
    │
    │  proxy_pass http://localhost:3000
    ▼
[OTP Gateway: 3000]
    │
    ├── [Redis: 6379]       (same host or dedicated container)
    └── [SQLite file | PostgreSQL: 5432]  (optional audit store)
```

All components run as Docker containers orchestrated by Docker Compose. See [`deployment-guide.md`](./deployment-guide.md) for details.

---

## Scalability & Resilience Notes

- The Go service is **stateless** — multiple instances can run behind a load balancer
- Redis must be shared across all instances (single node or Redis Cluster)
- **Graceful shutdown:** On `SIGTERM`, the HTTP server drains in-flight requests (10s timeout) and flushes the async audit log channel before exiting
- **Slowloris protection:** HTTP server sets `ReadHeaderTimeout: 5s` and `16 KB` max request body size
- For Phase 1 (single VPS), **Redis + SQLite (WAL)** is sufficient; switch to **PostgreSQL** (`pgxpool`) when scaling to multiple instances
