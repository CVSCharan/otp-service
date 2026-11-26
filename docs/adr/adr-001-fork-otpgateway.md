# ADR-001 — Fork knadh/otpgateway as Base

**Status:** Accepted
**Date:** 2026-11-26

## Context

We need a self-hosted OTP service to replace third-party providers (Twilio, Firebase OTP). The question was whether to build from scratch or adopt an existing open-source project.

After researching all available options (documented in `OSS-OTP-Research.md`), three categories were evaluated:
1. Dedicated OTP microservices
2. Full IAM platforms (Logto, SuperTokens, Authgear, Zitadel)
3. MFA engines (privacyIDEA)

## Decision

Fork **`knadh/otpgateway`** as the base project.

Reasons:
- Purpose-built for exactly our use case (multi-app OTP gateway)
- Multi-namespace/multi-tenancy is built in — each app gets its own namespace + secret
- Written in Go — single binary, low memory, easy to deploy
- Ships with a JS modal widget for frontends
- Author (Kiran Nadh) is a highly reputable open-source author
- MIT licensed — no restrictions on modification or commercial use
- 90% of what we need; gaps are well-defined and small

## Consequences

**Positive:**
- 2–3 days to production vs. 2–3 weeks from scratch
- Battle-tested core OTP logic
- Security model is already sound (we still audit it)

**Negative:**
- We carry the burden of staying in sync with upstream security fixes
- We are constrained by upstream's data model and plugin interface (acceptable)
- Go knowledge required for modifications (acceptable — Go is straightforward)
