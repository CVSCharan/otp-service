-- Atomic fixed-window rate limiter.
-- KEYS[1] = rate limit key (e.g. otp:rate:{ns}:{idHash} or otp:iprate:{ip})
-- ARGV[1] = max allowed requests in window
-- ARGV[2] = window TTL in seconds
-- Returns {1, current_count} if allowed, or {0, remaining_ttl} if rate limited.
local current = redis.call("INCR", KEYS[1])
if current == 1 then
    redis.call("EXPIRE", KEYS[1], tonumber(ARGV[2]))
end
if current > tonumber(ARGV[1]) then
    local ttl = redis.call("TTL", KEYS[1])
    if ttl < 0 then
        ttl = tonumber(ARGV[2])
        redis.call("EXPIRE", KEYS[1], ttl)
    end
    return {0, ttl}
end
return {1, current}
