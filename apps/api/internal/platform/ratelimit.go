package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// FailMode determines how the rate limiter behaves when Redis is unreachable or errors.
type FailMode int

const (
	// FailOpen allows requests when Redis errors (used for read/discovery routes).
	FailOpen FailMode = iota
	// FailClosed rejects requests with 503 SERVICE_UNAVAILABLE when Redis errors (used for auth routes).
	FailClosed
)

// RateLimitRule defines a named sliding-window limit and its Redis outage behavior.
type RateLimitRule struct {
	Group    string
	Limit    int
	Window   time.Duration
	FailMode FailMode
}

var (
	// RateLimitAuth limits authentication endpoints to 10 requests per 15 minutes per IP (fail-closed).
	RateLimitAuth = RateLimitRule{
		Group:    "auth",
		Limit:    10,
		Window:   15 * time.Minute,
		FailMode: FailClosed,
	}

	// RateLimitRead limits read/me/languages endpoints to 60 requests per 1 minute per subject (fail-open).
	RateLimitRead = RateLimitRule{
		Group:    "read",
		Limit:    60,
		Window:   time.Minute,
		FailMode: FailOpen,
	}

	// RateLimitPublish limits poem publishing to 10 requests per 1 hour per user (fail-open).
	RateLimitPublish = RateLimitRule{
		Group:    "publish",
		Limit:    10,
		Window:   time.Hour,
		FailMode: FailOpen,
	}

	// RateLimitSocialWrite limits social mutations to 60 requests per 1 minute per user (fail-open).
	RateLimitSocialWrite = RateLimitRule{
		Group:    "social_write",
		Limit:    60,
		Window:   time.Minute,
		FailMode: FailOpen,
	}
)

var slidingWindowLua = redis.NewScript(`
local key = KEYS[1]
local now = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]

redis.call('ZREMRANGEBYSCORE', key, '-inf', now - window)
local count = redis.call('ZCARD', key)
if count >= limit then
	local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
	local retryMs = window
	if oldest[2] ~= nil then
		retryMs = (tonumber(oldest[2]) + window) - now
	end
	if retryMs < 1000 then
		retryMs = 1000
	end
	return {0, math.ceil(retryMs / 1000)}
end

redis.call('ZADD', key, now, member)
redis.call('PEXPIRE', key, window)
return {1, 0}
`)

// RateLimiter enforces Redis sorted-set sliding-window rate limits.
type RateLimiter struct {
	client *redis.Client
	logger *slog.Logger
	now    func() time.Time
}

// NewRateLimiter creates a RateLimiter backed by Redis.
func NewRateLimiter(client *redis.Client, logger *slog.Logger) *RateLimiter {
	if logger == nil {
		logger = NewLogger(nil)
	}
	return &RateLimiter{
		client: client,
		logger: logger,
		now:    time.Now,
	}
}

// WithClock overrides the clock used by the rate limiter (for deterministic testing).
func (rl *RateLimiter) WithClock(now func() time.Time) {
	if now != nil {
		rl.now = now
	}
}

// Allow checks and consumes one slot in the sliding window for `rl:{group}:{subject}`.
func (rl *RateLimiter) Allow(ctx context.Context, group, subject string, limit int, window time.Duration) (bool, int, error) {
	if rl == nil || rl.client == nil {
		return false, 0, errors.New("redis client unavailable")
	}
	if group == "" {
		return false, 0, errors.New("rate limit group must not be empty")
	}
	if subject == "" {
		subject = "unknown"
	}
	if limit <= 0 || window <= 0 {
		return false, 0, errors.New("rate limit and window must be positive")
	}

	now := rl.now()
	nowMs := now.UnixMilli()
	windowMs := window.Milliseconds()
	if windowMs <= 0 {
		windowMs = 1
	}
	key := fmt.Sprintf("rl:%s:%s", group, subject)
	member := fmt.Sprintf("%d:%s", now.UnixNano(), uuid.NewString())

	res, err := slidingWindowLua.Run(ctx, rl.client, []string{key}, nowMs, windowMs, limit, member).Slice()
	if err != nil {
		return false, 0, fmt.Errorf("execute rate limit script: %w", err)
	}
	if len(res) != 2 {
		return false, 0, fmt.Errorf("unexpected rate limit script result length: %d", len(res))
	}

	allowedInt, ok1 := toInt64(res[0])
	retryInt, ok2 := toInt64(res[1])
	if !ok1 || !ok2 {
		return false, 0, fmt.Errorf("unexpected rate limit script types: %T, %T", res[0], res[1])
	}

	if allowedInt == 1 {
		return true, 0, nil
	}
	retryAfter := int(retryInt)
	if retryAfter < 1 {
		retryAfter = 1
	}
	return false, retryAfter, nil
}

// Check evaluates a RateLimitRule for subject and maps rejections or Redis outages to *ErrorResponse.
func (rl *RateLimiter) Check(ctx context.Context, rule RateLimitRule, subject string) *ErrorResponse {
	allowed, retryAfter, err := rl.Allow(ctx, rule.Group, subject, rule.Limit, rule.Window)
	if err != nil {
		rl.logger.Warn("rate_limiter_unavailable",
			"group", rule.Group,
			"fail_closed", rule.FailMode == FailClosed,
			"request_id", RequestIDFromContext(ctx),
			"error", err,
		)
		if rule.FailMode == FailClosed {
			return ServiceUnavailable("Rate limit service is temporarily unavailable.")
		}
		return nil
	}
	if !allowed {
		return RateLimited(CodeRateLimited, "Too many requests. Please try again later.", retryAfter)
	}
	return nil
}

// HumaMiddleware returns a Huma operation middleware enforcing rule with the key resolved by subjectFn.
func (rl *RateLimiter) HumaMiddleware(rule RateLimitRule, subjectFn func(huma.Context) string) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if rl == nil {
			if rule.FailMode == FailClosed {
				WriteHumaErrorResponse(ctx, ServiceUnavailable("Rate limit service is temporarily unavailable."))
				return
			}
			next(ctx)
			return
		}
		subject := ""
		if subjectFn != nil {
			subject = subjectFn(ctx)
		}
		if errResp := rl.Check(ctx.Context(), rule, subject); errResp != nil {
			WriteHumaErrorResponse(ctx, errResp)
			return
		}
		next(ctx)
	}
}

// ClientIP returns the host IP from r.RemoteAddr, intentionally ignoring untrusted X-Forwarded-For headers.
func ClientIP(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	return ClientIPFromAddr(r.RemoteAddr)
}

// ClientIPFromAddr strips the port from a RemoteAddr string and returns the host IP.
func ClientIPFromAddr(remoteAddr string) string {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return "unknown"
	}
	host, _, err := net.SplitHostPort(raw)
	if err == nil && host != "" {
		return host
	}
	return raw
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	default:
		return 0, false
	}
}
