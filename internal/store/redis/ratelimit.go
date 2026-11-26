package redis

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

//go:embed ratelimit.lua
var rateLimitLua string

//go:embed verify_begin.lua
var verifyBeginLua string

var (
	ErrRateLimited = errors.New("rate limit exceeded")
	ErrMaxAttempts = errors.New("max verification attempts reached")
)

// SecurityExt extends Redis with atomic Lua-backed rate limiting and TOCTOU-safe verification.
type SecurityExt struct {
	rdb             *goredis.Client
	rateLimitScript *goredis.Script
	verifyScript    *goredis.Script
}

// NewSecurityExt constructs a SecurityExt using an existing go-redis client.
func NewSecurityExt(rdb *goredis.Client) *SecurityExt {
	return &SecurityExt{
		rdb:             rdb,
		rateLimitScript: goredis.NewScript(rateLimitLua),
		verifyScript:    goredis.NewScript(verifyBeginLua),
	}
}

// AllowRate atomically checks and increments a rate limit key.
// Returns (allowed, retryAfterSeconds, err).
func (s *SecurityExt) AllowRate(ctx context.Context, key string, limit int, window time.Duration) (bool, int64, error) {
	res, err := s.runScript(ctx, s.rateLimitScript, []string{key}, limit, int(window.Seconds()))
	if err != nil {
		return false, 0, fmt.Errorf("rate limit script failed: %w", err)
	}
	if len(res) != 2 {
		return false, 0, fmt.Errorf("unexpected rate limit script result length %d", len(res))
	}
	allowed, _ := res[0].(int64)
	val, _ := res[1].(int64)
	return allowed == 1, val, nil
}

// ReserveVerifyAttempt atomically reserves 1 verification attempt before bcrypt comparison.
// Returns (hash, identifier, purpose, status, err) where status is "OK", "NOT_FOUND", or "MAX_ATTEMPTS".
func (s *SecurityExt) ReserveVerifyAttempt(ctx context.Context, tokenKey, namespace string, maxAttempts int) (string, string, string, string, error) {
	res, err := s.runScript(ctx, s.verifyScript, []string{tokenKey}, namespace, maxAttempts)
	if err != nil {
		return "", "", "", "", fmt.Errorf("verify_begin script failed: %w", err)
	}
	if len(res) == 0 {
		return "", "", "", "", errors.New("empty verify_begin script result")
	}
	status, _ := res[0].(string)
	if status != "OK" {
		return "", "", "", status, nil
	}
	if len(res) < 4 {
		return "", "", "", "", errors.New("malformed OK result from verify_begin")
	}
	hash, _ := res[1].(string)
	ident, _ := res[2].(string)
	purpose, _ := res[3].(string)
	return hash, ident, purpose, "OK", nil
}

func (s *SecurityExt) runScript(ctx context.Context, sc *goredis.Script, keys []string, args ...any) ([]any, error) {
	res, err := sc.Run(ctx, s.rdb, keys, args...).Slice()
	if err != nil && (err.Error() == "ERR unknown command 'EVALSHA'" || err.Error() == "ERR unknown command `EVALSHA`, with args beginning with: ") {
		return sc.Eval(ctx, s.rdb, keys, args...).Slice()
	}
	return res, err
}

// ConsumeToken atomically deletes an OTP token and returns true only if this caller deleted it.
func (s *SecurityExt) ConsumeToken(ctx context.Context, tokenKey string) (bool, error) {
	deleted, err := s.rdb.Del(ctx, tokenKey).Result()
	if err != nil {
		return false, fmt.Errorf("failed to consume token: %w", err)
	}
	return deleted == 1, nil
}

// SaveToken stores a hashed OTP session and sets the initial resend cooldown lock.
func (s *SecurityExt) SaveToken(ctx context.Context, otpID, hash, identifier, channel, purpose, namespace string, ttl, cooldown time.Duration) error {
	tokenKey := "otp:token:" + otpID
	pipe := s.rdb.Pipeline()
	pipe.HMSet(ctx, tokenKey,
		"hash", hash,
		"identifier", identifier,
		"channel", channel,
		"purpose", purpose,
		"namespace", namespace,
		"attempts", 0,
		"resends", 0,
	)
	pipe.Expire(ctx, tokenKey, ttl)
	pipe.Set(ctx, "otp:resend:"+otpID, "1", cooldown)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("failed to save OTP token: %w", err)
	}
	return nil
}

// PrepareResend checks cooldown, resend cap, and returns (identifier, channel, purpose, cooldownTTL, errCode).
func (s *SecurityExt) PrepareResend(ctx context.Context, otpID, namespace string, maxResends int) (string, string, string, int64, string) {
	resendKey := "otp:resend:" + otpID
	if exists, _ := s.rdb.Exists(ctx, resendKey).Result(); exists > 0 {
		ttl, _ := s.rdb.TTL(ctx, resendKey).Result()
		return "", "", "", int64(ttl.Seconds()), "RESEND_COOLDOWN"
	}

	tokenKey := "otp:token:" + otpID
	vals, err := s.rdb.HMGet(ctx, tokenKey, "namespace", "identifier", "channel", "purpose", "resends").Result()
	if err != nil || vals[0] == nil {
		return "", "", "", 0, "NOT_FOUND"
	}
	if ns, _ := vals[0].(string); ns != namespace {
		return "", "", "", 0, "NOT_FOUND"
	}
	resends, _ := s.rdb.HIncrBy(ctx, tokenKey, "resends", 1).Result()
	if int(resends) > maxResends {
		return "", "", "", 0, "MAX_RESENDS_REACHED"
	}

	ident, _ := vals[1].(string)
	ch, _ := vals[2].(string)
	purpose, _ := vals[3].(string)
	return ident, ch, purpose, 0, ""
}

// UpdateResentToken replaces the OTP hash and resets TTL + resend cooldown without resetting attempts.
func (s *SecurityExt) UpdateResentToken(ctx context.Context, otpID, newHash string, ttl, cooldown time.Duration) error {
	tokenKey := "otp:token:" + otpID
	pipe := s.rdb.Pipeline()
	pipe.HSet(ctx, tokenKey, "hash", newHash)
	pipe.Expire(ctx, tokenKey, ttl)
	pipe.Set(ctx, "otp:resend:"+otpID, "1", cooldown)
	_, err := pipe.Exec(ctx)
	return err
}

// GetIdempotency returns a cached otpId for an Idempotency-Key if present.
func (s *SecurityExt) GetIdempotency(ctx context.Context, key string) (string, bool) {
	val, err := s.rdb.Get(ctx, "otp:idem:"+key).Result()
	if err != nil || val == "" {
		return "", false
	}
	return val, true
}

// SetIdempotency caches an otpId for 60s against an Idempotency-Key.
func (s *SecurityExt) SetIdempotency(ctx context.Context, key, otpID string) {
	_ = s.rdb.Set(ctx, "otp:idem:"+key, otpID, 60*time.Second).Err()
}
