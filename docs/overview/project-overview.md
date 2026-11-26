# Project Overview

## What Is This?

A self-hosted OTP (One-Time Password) microservice that replaces third-party services like Twilio Verify, Firebase OTP, and AWS SNS. It is built by forking and extending **[knadh/otpgateway](https://github.com/knadh/otpgateway)** — a lightweight, production-grade Go-based OTP gateway — with additional capabilities tailored to our requirements.

The service acts as a **single, centralized OTP gateway** that all internal apps call. Each app authenticates using its own API key (namespace + secret). The service handles generation, delivery, verification, rate limiting, and audit logging internally.

---

## Goals

| Goal | Detail |
|---|---|
| **Cost** | Eliminate per-OTP charges from third-party vendors (~90% cost saving) |
| **Privacy** | All OTP data stays on our own infrastructure |
| **Multi-app** | One service serves all our apps via namespaced API keys |
| **Pluggable delivery** | Swap SMS/email providers without changing app code |
| **Production-ready** | Rate limiting, audit logs, monitoring, TLS out of the box |

---

## Scope

### In Scope (Phase 1 — Launch)
- OTP generation (6-digit, cryptographically secure)
- OTP delivery via **Email** (HTTP API: Resend / ZeptoMail / AWS SES, or SMTP) and **SMS** (Indian DLT providers: Fast2SMS primary + MSG91 fallback)
- OTP verification with atomic attempt limits and expiry
- Resend with cooldown (preserving attempt count)
- Per-app API key authentication (namespace + secret via HMAC-SHA256)
- Rate limiting per identifier and per IP (atomic Redis Lua)
- Tiered audit log (`none` | `sqlite` | `postgres`)
- Redis-backed OTP store with TTL
- Docker Compose deployment + Nginx + TLS + Prometheus/Alertmanager

### Phase 2+ (Post-Release Expansion)
- **WhatsApp Business API** (Meta Authentication Templates — ~₹0.115/msg in India, cheaper than SMS)
- **Telegram Bot** delivery (₹0/msg for users who link Telegram)
- TOTP (authenticator app) support
- Admin UI dashboard

### Explicitly Excluded
- **EmailJS** (client-side contact-form tool — insecure and unsuitable for backend OTPs)
- **Apple iMessage** (Apple provides no public server API for programmatic OTPs; Mac-relay workarounds violate ToS)

---

## Base Project

| Item | Value |
|---|---|
| **Forked from** | `knadh/otpgateway` |
| **Language** | Go |
| **License** | MIT |
| **Author** | Kiran Nadh (creator of `listmonk`, `koanf`) |
| **Repo** | https://github.com/knadh/otpgateway |

We fork this project, retain its core logic, and layer on customizations described in [`customization-plan.md`](./customization-plan.md).

---

## Naming & Conventions

| Item | Convention |
|---|---|
| Documentation files | `kebab-case.md` |
| Go packages | `lowercase` |
| Config keys | `snake_case` (TOML) |
| Environment variables | `UPPER_SNAKE_CASE` |
| API endpoints | `/api/v1/kebab-case` |
| Docker service names | `kebab-case` |

---

## Repository Structure

```
otp-service/
├── cmd/
│   └── otpgateway/        # Main entrypoint (forked)
├── internal/
│   ├── providers/         # Delivery provider adapters
│   │   ├── email/
│   │   └── sms/
│   ├── store/
│   │   └── redis/         # Redis OTP store (added)
│   ├── audit/             # Postgres audit logger (added)
│   └── metrics/           # Prometheus metrics (added)
├── config/
│   └── config.sample.toml
├── docker/
│   ├── Dockerfile
│   └── docker-compose.yml
├── docs/                  # ← You are here
└── migrations/            # SQL migration files
```

---

## Related Documents

| Document | Purpose |
|---|---|
| [`architecture.md`](./architecture.md) | System design and component diagram |
| [`api-reference.md`](./api-reference.md) | Full REST API specification |
| [`database-schema.md`](./database-schema.md) | PostgreSQL schema |
| [`redis-design.md`](./redis-design.md) | Redis key structure and TTL strategy |
| [`security-model.md`](./security-model.md) | Security decisions and threat model |
| [`delivery-adapters.md`](./delivery-adapters.md) | SMS/Email provider integration |
| [`configuration.md`](./configuration.md) | All config options and env vars |
| [`deployment-guide.md`](./deployment-guide.md) | Docker, Nginx, TLS setup |
| [`development-guide.md`](./development-guide.md) | Local dev setup and contribution guide |
| [`customization-plan.md`](./customization-plan.md) | What we add on top of otpgateway |
| [`admin-dashboard.md`](./admin-dashboard.md) | Embedded Admin UI & control-plane API |
| [`monitoring.md`](./monitoring.md) | Metrics, alerting, Grafana |
| [`adr/`](./adr/) | Architecture Decision Records |
