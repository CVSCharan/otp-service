# ADR-004 — Persist Audit Logs to PostgreSQL

**Status:** Accepted
**Date:** 2026-11-26

## Context

We need a durable record of all OTP events (sent, verified, failed) for debugging, analytics, billing reconciliation, and potential compliance needs.

Options:
1. No persistence (Redis only — ephemeral)
2. Write to log files
3. PostgreSQL

## Decision

Support a **tiered `AuditStore` interface** (`none` | `sqlite` | `postgres`) via an async, non-blocking audit writer:
- **Phase 1 (single VPS / minimal cost):** Use **SQLite (WAL mode)** or `none` (0 MB extra RAM overhead).
- **Phase 2+ (multi-instance / analytics):** Switch `AUDIT_DRIVER=postgres` to write to **PostgreSQL**.

## Consequences

**Positive:**
- Queryable with SQL (debugging, analytics, fraud detection)
- Durable across Redis restarts and OTP expiry
- Identifier stored as keyed `HMAC-SHA256(identifier, AUDIT_PEPPER)` hash — PII-safe
- Async write path means OTP latency is unaffected by DB write speed

**Negative:**
- PostgreSQL is an additional infrastructure component
- Async writes mean there is a small window where an event could be lost on crash (acceptable for audit logs — OTP flow is not affected)

**Design note:** Audit writes happen on a goroutine channel. The main request path completes before the DB write. If the DB is down, audit writes are queued in memory (bounded channel) and dropped gracefully — the OTP flow continues.
