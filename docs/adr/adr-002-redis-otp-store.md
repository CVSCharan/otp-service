# ADR-002 — Use Redis for OTP Token Storage

**Status:** Accepted
**Date:** 2026-11-26

## Context

OTP tokens need to be stored temporarily (5-minute TTL) and retrieved quickly on every verify request. Upstream `knadh/otpgateway` v3 already includes both an in-memory store and a Redis store (`[store.redis]`).

## Decision

Use **Redis** (extending upstream's `[store.redis]`) as the OTP token, rate-limit, and resend-cooldown store in production, rather than the in-memory store.

## Consequences

**Positive:**
- TTL is natively supported — no background expiry job needed
- Atomic operations (`INCR`, `SET NX`) prevent race conditions on attempt counting
- Sub-millisecond reads and writes
- Multiple service instances can share one Redis (enables horizontal scaling)
- Rate limit counters and resend cooldown locks also move to Redis (consistent, shared state)

**Negative:**
- Redis is an additional infrastructure component to operate and monitor
- If Redis becomes unavailable, the OTP service is fully degraded
- Redis data is lost on restart without persistence (acceptable — users can request a new OTP)
