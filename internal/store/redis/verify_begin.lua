-- Atomic verify-attempt reservation (prevents TOCTOU race conditions).
-- KEYS[1] = otp:token:{otpId}
-- ARGV[1] = caller_namespace
-- ARGV[2] = max_attempts
-- Returns {"NOT_FOUND"} | {"MAX_ATTEMPTS"} | {"OK", hash, identifier, purpose}
local ns = redis.call("HGET", KEYS[1], "namespace")
if not ns or ns ~= ARGV[1] then
    return {"NOT_FOUND"}
end

local attempts = redis.call("HINCRBY", KEYS[1], "attempts", 1)
if attempts > tonumber(ARGV[2]) then
    redis.call("DEL", KEYS[1])
    return {"MAX_ATTEMPTS"}
end

local hash = redis.call("HGET", KEYS[1], "hash")
local id = redis.call("HGET", KEYS[1], "identifier")
local purpose = redis.call("HGET", KEYS[1], "purpose")
return {"OK", hash, id, purpose}
