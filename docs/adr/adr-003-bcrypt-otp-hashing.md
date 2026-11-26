# ADR-003 — Hash OTPs with bcrypt Before Storage

**Status:** Accepted
**Date:** 2026-11-26

## Context

OTP codes need to be stored in Redis so they can be compared on verify. Options:
1. Store plaintext
2. Store SHA-256 hash
3. Store bcrypt hash

## Decision

Store OTP codes as **bcrypt hashes** (cost 10) in Redis.

## Consequences

**Positive:**
- If Redis is compromised, attackers cannot recover raw OTP codes
- bcrypt is timing-attack resistant (constant-time comparison built in)
- cost=10 is fast enough (~100ms on modern hardware) — acceptable for OTP use since it's called once per verify attempt

**Negative:**
- bcrypt adds ~100ms to verify latency (acceptable, not user-perceptible)
- Slightly more complex than plaintext storage

**Rejected alternatives:**
- **Plaintext**: Unacceptable — Redis compromise → all active OTPs exposed
- **SHA-256**: Faster than bcrypt but vulnerable to timing attacks and offline GPU cracking if Redis is compromised
