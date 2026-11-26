# ADR-006 — Runtime Choice: Go vs Node.js 22 LTS vs Bun

**Status:** Accepted
**Date:** 2026-11-26

## Context

We are building a sensitive, login-critical OTP microservice that must run reliably on minimal infrastructure (1 vCPU, 512 MB–1 GB RAM) with strict type safety, predictable p99 latency, and low operational overhead.

Three runtimes were evaluated:
1. **Go** (with `knadh/otpgateway` fork)
2. **Node.js 22 LTS** + TypeScript + Fastify
3. **Bun** + TypeScript

## Comparison

| Dimension | Go | Node.js 22 LTS (TS) | Bun (TS) |
|---|---|---|---|
| **Type Safety** | True compile-time static types (cannot ship type errors; no runtime `any` leaks) | Compile-time only (`tsc`); stripped at runtime; `JSON.parse`/external inputs still need Zod | Same as Node (TypeScript is erased at runtime) |
| **Idle RAM Footprint** | **15–30 MB** | 50–90 MB (V8 overhead) | 30–50 MB (JSC) |
| **Throughput / p99 Latency** | **Best** (multi-core goroutines, low-pause GC) | Moderate-High (single-threaded event loop) | Highest in synthetic single-node tests; degrades under heavy concurrent GC |
| **Long-Running Stability** | **Battle-tested** for network/auth daemons | **Battle-tested** (15+ years V8 tuning) | Medium (occasional native/JSC memory spikes under sustained load) |
| **Docker Image Size** | **~15–25 MB** (single static binary) | ~150–250 MB (`node_modules`) | ~90–150 MB |
| **Ecosystem / Open Source** | `knadh/otpgateway` (90% built) | Build from scratch | Build from scratch |
| **Team Familiarity** | Go learning curve if JS-only team | Zero curve for JS/TS teams | Zero curve for JS/TS teams |

## Decision

Use **Go** (via our `knadh/otpgateway` fork).

**Reasons:**
1. **Memory & Cost:** Go idles at ~15–30 MB RAM, letting the entire stack (OTP Service + Redis + SQLite) fit comfortably on a ₹0–₹415/month micro-VPS.
2. **True Type Safety & Concurrency:** Go's compiler enforces types end-to-end (including `crypto`, `database/sql`, and JSON structs), and `go test -race ./...` catches concurrency bugs before production.
3. **Zero-Dependency Deployment:** Compiles to a single ~20 MB static binary — no `node_modules`, no runtime version drift.
4. **Fork Advantage:** `knadh/otpgateway` is already written in clean Go. Rewriting it in Node/Bun would throw away 2–3 weeks of battle-tested work.

## When to Reconsider (Trade-off)

If your team **only knows TypeScript** and has zero desire to maintain Go code (e.g., if you plan heavy custom business logic inside the OTP service), **Node.js 22 LTS + Fastify + TypeScript + Zod** is the safer JS choice over **Bun** for a critical auth service due to V8's decade-long stability track record.
