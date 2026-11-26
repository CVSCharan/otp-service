# Architecture Decision Records (ADR)

This directory contains Architecture Decision Records — short documents that capture important architectural decisions made during the development of the OTP service.

## Index

| ID | Title | Status | Date |
|---|---|---|---|
| [ADR-001](./adr-001-fork-otpgateway.md) | Fork knadh/otpgateway as base | Accepted | 2026-11-26 |
| [ADR-002](./adr-002-redis-otp-store.md) | Use Redis for OTP token storage | Accepted | 2026-11-26 |
| [ADR-003](./adr-003-bcrypt-otp-hashing.md) | Hash OTPs with bcrypt before storage | Accepted | 2026-11-26 |
| [ADR-004](./adr-004-postgres-audit-log.md) | Persist audit logs to PostgreSQL | Accepted | 2026-11-26 |
| [ADR-005](./adr-005-identifier-hashing.md) | Hash identifiers before persisting | Accepted | 2026-11-26 |
| [ADR-006](./adr-006-runtime-go-vs-node-bun.md) | Runtime choice: Go vs Node.js vs Bun | Accepted | 2026-11-26 |

---

## ADR Template

```markdown
# ADR-NNN — Title

**Status:** Proposed | Accepted | Deprecated | Superseded by ADR-NNN

**Date:** YYYY-MM-DD

## Context
What is the problem or situation that requires a decision?

## Decision
What is the decision we made?

## Consequences
What are the trade-offs, positive and negative?
```
