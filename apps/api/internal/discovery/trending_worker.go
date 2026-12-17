package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	trendingCacheTTL   = 30 * time.Minute
	trendingWindowHrs  = int32(24)
	trendingTagsPrefix = "trending:tags:"
	trendingPoemPrefix = "trending:poems:"
)

type cachedTrendingTags struct {
	ComputedAt time.Time            `json:"computedAt"`
	Hashtags   []TrendingHashtagDTO `json:"hashtags"`
}

type cachedTrendingPoems struct {
	ComputedAt time.Time   `json:"computedAt"`
	PoemIDs    []uuid.UUID `json:"poemIds"`
}

// TrendingRefresher computes 24h per-language trending hashtags and poem IDs and caches them in Redis.
type TrendingRefresher struct {
	queries db.Querier
	redis   *redis.Client
	logger  *slog.Logger
	now     func() time.Time
}

// NewTrendingRefresher constructs a TrendingRefresher for worker scheduling and cache backfill.
func NewTrendingRefresher(queries db.Querier, redisClient *redis.Client, logger *slog.Logger) *TrendingRefresher {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &TrendingRefresher{
		queries: queries,
		redis:   redisClient,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the clock used for trending cache computedAt timestamps.
func (r *TrendingRefresher) WithClock(now func() time.Time) {
	if now != nil {
		r.now = now
	}
}

// RefreshAll computes and caches 24h trending hashtags and poem IDs across all active languages.
func (r *TrendingRefresher) RefreshAll(ctx context.Context) error {
	if r == nil || r.queries == nil {
		return errors.New("trending refresher is not initialized")
	}
	langs, err := r.queries.ListActiveLanguages(ctx)
	if err != nil {
		return fmt.Errorf("list active languages for trending refresh: %w", err)
	}

	var errs []error
	for _, lang := range langs {
		if _, _, langErr := r.RefreshLanguage(ctx, lang.Code); langErr != nil {
			errs = append(errs, fmt.Errorf("refresh trending for %s: %w", lang.Code, langErr))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	r.logger.Info("trending_refresh_completed", "languages", len(langs))
	return nil
}

// RefreshLanguage computes and caches 24h trending hashtags and poem IDs for a single language.
func (r *TrendingRefresher) RefreshLanguage(ctx context.Context, lang string) ([]TrendingHashtagDTO, []uuid.UUID, error) {
	if r == nil || r.queries == nil {
		return nil, nil, errors.New("trending refresher is not initialized")
	}

	computedAt := r.now().UTC()
	hashtags, err := r.computeHashtags(ctx, lang)
	if err != nil {
		return nil, nil, err
	}
	poemIDs, err := r.computePoemIDs(ctx, lang)
	if err != nil {
		return nil, nil, err
	}

	if r.redis != nil {
		if cacheErr := r.writeTagsCache(ctx, lang, cachedTrendingTags{
			ComputedAt: computedAt,
			Hashtags:   hashtags,
		}); cacheErr != nil {
			return hashtags, poemIDs, cacheErr
		}
		if cacheErr := r.writePoemsCache(ctx, lang, cachedTrendingPoems{
			ComputedAt: computedAt,
			PoemIDs:    poemIDs,
		}); cacheErr != nil {
			return hashtags, poemIDs, cacheErr
		}
	}
	return hashtags, poemIDs, nil
}

func (r *TrendingRefresher) computeHashtags(ctx context.Context, lang string) ([]TrendingHashtagDTO, error) {
	rows, err := r.queries.ListTrendingHashtags24h(ctx, lang)
	if err != nil {
		return nil, fmt.Errorf("query trending hashtags for %s: %w", lang, err)
	}
	hashtags := make([]TrendingHashtagDTO, 0, len(rows))
	for _, row := range rows {
		hashtags = append(hashtags, TrendingHashtagDTO{
			NormalizedTag:   row.NormalizedTag,
			DisplayTag:      row.DisplayTag,
			PoemCount:       row.PoemCount,
			EngagementScore: row.EngagementScore,
		})
	}
	return hashtags, nil
}

func (r *TrendingRefresher) computePoemIDs(ctx context.Context, lang string) ([]uuid.UUID, error) {
	ids, err := r.queries.ListTrendingPoemIDs24h(ctx, lang)
	if err != nil {
		return nil, fmt.Errorf("query trending poems for %s: %w", lang, err)
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func (r *TrendingRefresher) writeTagsCache(ctx context.Context, lang string, payload cachedTrendingTags) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal trending tags cache for %s: %w", lang, err)
	}
	if err := r.redis.Set(ctx, trendingTagsKey(lang), raw, trendingCacheTTL).Err(); err != nil {
		return fmt.Errorf("write redis %s: %w", trendingTagsKey(lang), err)
	}
	return nil
}

func (r *TrendingRefresher) writePoemsCache(ctx context.Context, lang string, payload cachedTrendingPoems) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal trending poems cache for %s: %w", lang, err)
	}
	if err := r.redis.Set(ctx, trendingPoemsKey(lang), raw, trendingCacheTTL).Err(); err != nil {
		return fmt.Errorf("write redis %s: %w", trendingPoemsKey(lang), err)
	}
	return nil
}

func trendingTagsKey(lang string) string {
	return trendingTagsPrefix + lang
}

func trendingPoemsKey(lang string) string {
	return trendingPoemPrefix + lang
}
