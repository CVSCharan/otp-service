# Redis Design

Redis is the **primary runtime store** for OTP tokens. It is chosen because:
- **TTL support is native** — OTPs automatically expire without a background job
- **Atomic operations** — `INCR`, `SET NX`, `EXPIRE` are atomic, preventing race conditions
- **Blazing fast** — sub-millisecond reads/writes for high-throughput OTP flows
- **No complex queries** — OTP lookups are always by key, never by scan

---

## Key Schema

All keys are prefixed with `otp:` to namespace away from any other Redis usage.

### `otp:token:{otpId}`

Stores the OTP session. Created on `/send`, deleted on successful `/verify` or expiry.

```
Key:    otp:token:otp_8f3k2m9xABC
Type:   Hash (HSET)
TTL:    300 seconds (5 minutes, configurable)
```

**Fields:**

| Field | Type | Example | Description |
|---|---|---|---|
| `hash` | string | `$2a$10$...` | bcrypt hash (cost=10) of the raw OTP code |
| `identifier` | string | `+919876543210` | Phone or email (stored raw here, deleted on verify) |
| `channel` | string | `sms` | Delivery channel used |
| `purpose` | string | `login` | Purpose tag from client |
| `namespace` | string | `app-a` | App that created this OTP |
| `attempts` | integer | `0` | Number of failed verify attempts |

**Operations (Atomic Lua Scripts to Prevent TOCTOU Race Conditions):**

> **Why Lua?** Without atomic attempt reservation, 50 concurrent `/verify` requests can all read `attempts = 0` before any increments it, bypassing the 5-attempt limit. Similarly, `DEL` must return `1` on match so concurrent requests cannot replay the same valid OTP.

```redis
# 1. On /send — create
HSET otp:token:otp_abc hash "$2a$10$..." identifier "+91..." channel "sms" purpose "login" namespace "app-a" attempts 0 resends 0
EXPIRE otp:token:otp_abc 300

# 2. On /verify — atomically reserve 1 attempt BEFORE bcrypt comparison (Lua)
-- KEYS[1] = otp:token:{otpId}
-- ARGV[1] = caller_namespace
-- ARGV[2] = max_attempts (e.g. 5)
local ns = redis.call("HGET", KEYS[1], "namespace")
if not ns then return {"NOT_FOUND"} end
if ns ~= ARGV[1] then return {"NOT_FOUND"} end
local attempts = redis.call("HINCRBY", KEYS[1], "attempts", 1)
if attempts > tonumber(ARGV[2]) then
    redis.call("DEL", KEYS[1])
    return {"MAX_ATTEMPTS"}
end
local hash = redis.call("HGET", KEYS[1], "hash")
local id = redis.call("HGET", KEYS[1], "identifier")
local purpose = redis.call("HGET", KEYS[1], "purpose")
return {"OK", hash, id, purpose}

# 3. On /verify — if bcrypt matches, atomically consume (single-use)
DEL otp:token:otp_abc
# Only return valid:true if DEL returned 1! If 0, a concurrent request already consumed it.
```

---

### `otp:rate:{namespace}:{identifierHash}`

Fixed/sliding rate limiter — counts how many OTPs have been sent to an identifier in the past hour.

```
Key:    otp:rate:app-a:<hmac_sha256_of_identifier>
Type:   String (integer counter)
TTL:    3600 seconds (1 hour, set only on first increment)
```

**Operations (Atomic Lua Script):**

Using a Lua script prevents a race condition where a crash between `INCR` and `EXPIRE` leaves a permanent key, and ensures the TTL is set **only on the first request** (`count == 1`) instead of resetting on every send:

```lua
-- KEYS[1] = otp:rate:{namespace}:{identifierHash}
-- ARGV[1] = limit (e.g. 3)
-- ARGV[2] = window_seconds (e.g. 3600)
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("EXPIRE", KEYS[1], tonumber(ARGV[2]))
end
if current > tonumber(ARGV[1]) then
    local ttl = redis.call("TTL", KEYS[1])
    return {0, ttl}  -- rate limited, return retryAfter
end
return {1, current}  -- allowed
```

---

### `otp:iprate:{clientIP}`

Per-IP rate limiter to prevent distributed SMS pumping / credential stuffing.

```
Key:    otp:iprate:203.0.113.10
Type:   String (integer counter)
TTL:    900 seconds (15 minutes)
Limit:  20 requests per 15 minutes (configurable)
```

Uses the same atomic Lua script as `otp:rate:*`. Note: Uses `X-Real-IP` forwarded by Nginx.

---

### `otp:resend:{otpId}`

Cooldown lock that prevents resending the same OTP too quickly.

```
Key:    otp:resend:otp_8f3k2m9xABC
Type:   String ("1")
TTL:    60 seconds (configurable)
```

**Operations:**
```redis
# On /send — set cooldown
SET otp:resend:otp_abc 1 EX 60 NX

# On /resend — check
EXISTS otp:resend:otp_abc
# If exists → reject with 429, include TTL as retryAfter

# Get remaining cooldown
TTL otp:resend:otp_abc
```

---

### `otp:app:{namespace}` (optional cache)

Cache of the app's metadata (resolved from Postgres) to avoid a DB hit on every request.

```
Key:    otp:app:app-a
Type:   Hash
TTL:    300 seconds
```

**Fields:** `id`, `is_active`, `allowed_channels`

This avoids a PostgreSQL round-trip on every request. Invalidated when an app is updated.

---

## Full Key Summary

| Key Pattern | Type | TTL | Purpose |
|---|---|---|---|
| `otp:token:{otpId}` | Hash | 300s | Active OTP session |
| `otp:rate:{ns}:{idHash}` | String (int) | 3600s | Send rate limiter (atomic Lua) |
| `otp:iprate:{ip}` | String (int) | 900s | Per-IP rate limiter (atomic Lua) |
| `otp:resend:{otpId}` | String | 60s | Resend cooldown lock |
| `otp:app:{namespace}` | Hash | 300s | App metadata cache |

---

## Redis Configuration Recommendations

```
# redis.conf recommended settings for OTP service

maxmemory 256mb
maxmemory-policy allkeys-lru   # evict LRU keys if memory is full

# Persistence: for OTP tokens, we can afford to lose data on restart
# (users can request a new OTP). RDB snapshots are enough.
save 900 1
save 300 10
save 60 10000

# Disable AOF for performance (OTP data is ephemeral)
appendonly no

# Bind to localhost only — never expose Redis publicly
bind 127.0.0.1 ::1
requirepass your_strong_redis_password

# Reasonable connection limit
maxclients 100
```

---

## Connection Pooling

Use a Redis connection pool in the Go service:

```go
rdb := redis.NewClient(&redis.Options{
    Addr:         cfg.RedisURL,
    Password:     cfg.RedisPassword,
    DB:           0,
    PoolSize:     20,
    MinIdleConns: 5,
    DialTimeout:  3 * time.Second,
    ReadTimeout:  2 * time.Second,
    WriteTimeout: 2 * time.Second,
})
```

---

## Failure Modes

| Scenario | Behavior |
|---|---|
| Redis unreachable on `/send` | Return `503` — do not send OTP without being able to store it |
| Redis unreachable on `/verify` | Return `503` — cannot verify without reading the token |
| Redis key evicted before TTL | Treated as expired — user requests a new OTP |
| Redis reconnects mid-request | Go Redis client auto-reconnects with backoff |

---

## Monitoring Redis Health

The `/health` endpoint pings Redis:

```go
if err := rdb.Ping(ctx).Err(); err != nil {
    health["redis"] = "disconnected"
}
```

Prometheus metrics to watch:
- `redis_connected_clients`
- `redis_keyspace_hits_total` / `redis_keyspace_misses_total` (hit rate)
- `redis_memory_used_bytes`
- Custom: `otp_active_tokens` (DBSIZE filtered by prefix)
