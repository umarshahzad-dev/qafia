package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	// JobTypeAnalysis identifies an asynchronous literary analysis job.
	JobTypeAnalysis = "analysis"
	// JobTypeGenerate identifies an asynchronous draft generation job.
	JobTypeGenerate = "generate"

	// AnalysisDailyLimit is the per-user UTC daily limit for uncached AI poem analyses.
	AnalysisDailyLimit = 10
	// GenerateDailyLimit is the per-user UTC daily limit for AI poem draft generations.
	GenerateDailyLimit = 5
)

// QuotaWindowDTO describes a user's daily quota usage and reset boundary for an AI capability.
type QuotaWindowDTO struct {
	Used      int       `json:"used"`
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	ResetsAt  time.Time `json:"resetsAt"`
}

// QuotaSummaryDTO bundles daily AI quota windows for analysis and draft generation.
type QuotaSummaryDTO struct {
	Analysis QuotaWindowDTO `json:"analysis"`
	Generate QuotaWindowDTO `json:"generate"`
}

var consumeQuotaLua = redis.NewScript(`
local key = KEYS[1]
local limit = tonumber(ARGV[1])
local expireAt = tonumber(ARGV[2])
local current = tonumber(redis.call('GET', key) or '0')
if current >= limit then
	return {0, current}
end
local nextVal = redis.call('INCR', key)
if nextVal == 1 then
	redis.call('EXPIREAT', key, expireAt)
end
return {1, nextVal}
`)

var releaseQuotaLua = redis.NewScript(`
local key = KEYS[1]
local current = tonumber(redis.call('GET', key) or '0')
if current <= 0 then
	return 0
end
return redis.call('DECR', key)
`)

type quotaStore struct {
	redis *redis.Client
	now   func() time.Time
}

func newQuotaStore(redisClient *redis.Client, now func() time.Time) *quotaStore {
	if now == nil {
		now = time.Now
	}
	return &quotaStore{
		redis: redisClient,
		now:   now,
	}
}

func (q *quotaStore) consume(ctx context.Context, userID uuid.UUID, jobType string) (allowed bool, retryAfterSec int, usedAt time.Time, err error) {
	if q == nil || q.redis == nil {
		return false, 0, time.Time{}, errors.New("redis client unavailable")
	}
	limit, ok := quotaLimitForType(jobType)
	if !ok {
		return false, 0, time.Time{}, fmt.Errorf("unknown ai job type %q", jobType)
	}

	nowUTC := q.now().UTC()
	nextMidnight := nextUTCMidnight(nowUTC)
	key := quotaRedisKey(jobType, userID, nowUTC)

	res, err := consumeQuotaLua.Run(ctx, q.redis, []string{key}, limit, nextMidnight.Unix()).Slice()
	if err != nil {
		return false, 0, nowUTC, fmt.Errorf("execute ai quota script: %w", err)
	}
	if len(res) != 2 {
		return false, 0, nowUTC, fmt.Errorf("unexpected ai quota script result len: %d", len(res))
	}
	allowedInt, ok := res[0].(int64)
	if !ok {
		return false, 0, nowUTC, fmt.Errorf("unexpected ai quota allowed type %T", res[0])
	}
	if allowedInt == 1 {
		return true, 0, nowUTC, nil
	}

	retryAfter := int(math.Ceil(nextMidnight.Sub(nowUTC).Seconds()))
	if retryAfter < 1 {
		retryAfter = 1
	}
	return false, retryAfter, nowUTC, nil
}

func (q *quotaStore) release(ctx context.Context, userID uuid.UUID, jobType string, at time.Time) error {
	if q == nil || q.redis == nil {
		return errors.New("redis client unavailable")
	}
	if at.IsZero() {
		at = q.now().UTC()
	}
	key := quotaRedisKey(jobType, userID, at.UTC())
	return releaseQuotaLua.Run(ctx, q.redis, []string{key}).Err()
}

func (q *quotaStore) summary(ctx context.Context, userID uuid.UUID) (QuotaSummaryDTO, error) {
	if q == nil || q.redis == nil {
		return QuotaSummaryDTO{}, errors.New("redis client unavailable")
	}
	nowUTC := q.now().UTC()
	resetAt := nextUTCMidnight(nowUTC)
	analysisKey := quotaRedisKey(JobTypeAnalysis, userID, nowUTC)
	generateKey := quotaRedisKey(JobTypeGenerate, userID, nowUTC)

	vals, err := q.redis.MGet(ctx, analysisKey, generateKey).Result()
	if err != nil {
		return QuotaSummaryDTO{}, fmt.Errorf("read ai quota summary: %w", err)
	}

	analysisUsed := parseRedisCounter(vals, 0)
	generateUsed := parseRedisCounter(vals, 1)

	return QuotaSummaryDTO{
		Analysis: buildQuotaWindow(analysisUsed, AnalysisDailyLimit, resetAt),
		Generate: buildQuotaWindow(generateUsed, GenerateDailyLimit, resetAt),
	}, nil
}

func quotaLimitForType(jobType string) (int, bool) {
	switch jobType {
	case JobTypeAnalysis:
		return AnalysisDailyLimit, true
	case JobTypeGenerate:
		return GenerateDailyLimit, true
	default:
		return 0, false
	}
}

func quotaRedisKey(jobType string, userID uuid.UUID, utcTime time.Time) string {
	return fmt.Sprintf("ai:quota:%s:%s:%s", jobType, userID.String(), utcTime.UTC().Format("2006-01-02"))
}

func nextUTCMidnight(utcTime time.Time) time.Time {
	t := utcTime.UTC()
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
}

func parseRedisCounter(vals []any, idx int) int {
	if idx < 0 || idx >= len(vals) || vals[idx] == nil {
		return 0
	}
	switch v := vals[idx].(type) {
	case string:
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0
		}
		return n
	case []byte:
		n, err := strconv.Atoi(string(v))
		if err != nil || n < 0 {
			return 0
		}
		return n
	case int64:
		if v < 0 {
			return 0
		}
		return int(v)
	default:
		return 0
	}
}

func buildQuotaWindow(used, limit int, resetsAt time.Time) QuotaWindowDTO {
	if used < 0 {
		used = 0
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	return QuotaWindowDTO{
		Used:      used,
		Limit:     limit,
		Remaining: remaining,
		ResetsAt:  resetsAt,
	}
}
