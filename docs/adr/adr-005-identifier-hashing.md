# ADR-005 — Hash Identifiers Before Persisting

**Status:** Accepted
**Date:** 2026-11-26

## Context

Phone numbers and email addresses (the OTP `identifier`) are PII (Personally Identifiable Information). Storing them in plaintext in the audit log creates privacy and compliance risk.

Options:
1. Store plaintext
2. Store encrypted (AES-256)
3. Store SHA-256 hash (one-way)

## Decision

Normalize identifiers (E.164 for phones, lowercase+trimmed for emails) and store them as **keyed `HMAC-SHA256(identifier, AUDIT_PEPPER)` hashes** in the audit log (`otp_logs.identifier_hash`). Raw identifiers are only held in Redis during the active OTP session and are deleted on expiry or verify.

> **Why `HMAC-SHA256` with a pepper instead of plain `SHA-256`?** Phone numbers have a small search space (~$10^{10}$ numbers). Plain `SHA-256` is vulnerable to GPU rainbow-table reversal; an external `AUDIT_PEPPER` (never stored in the DB) prevents reversal even if the DB is dumped.

## Consequences

**Positive:**
- SQLite / PostgreSQL compromise does not expose real phone numbers or emails
- `HMAC-SHA256` with a fixed `AUDIT_PEPPER` is deterministic — the same identifier always produces the same hash, so we can still query "how many OTPs were sent to this identifier" without storing PII or exposing it to rainbow tables
- No key management overhead (unlike AES encryption)

**Negative:**
- Cannot reverse the hash to find the original identifier (intentional)
- Cannot send follow-up communications based on audit log alone

**Rejected alternatives:**
- **Plaintext**: Unacceptable for PII compliance (GDPR, IT Act)
- **AES encryption**: More complex; requires key management; reversible (unnecessary — we don't need to retrieve the raw identifier from the audit log)
