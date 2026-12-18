package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	defaultLanguageCode = textnorm.LangEN
	maxSearchQueryRunes = 100
	maxHashtagRunes     = 30
	searchAllUserLimit  = 5
	forYouFastMinScore  = 1.5
)

type storedAIAnalysisPayload struct {
	Form          string   `json:"form"`
	Style         string   `json:"style"`
	Themes        []string `json:"themes"`
	RhymeScheme   string   `json:"rhymeScheme"`
	Meter         string   `json:"meter"`
	StanzaPattern string   `json:"stanzaPattern"`
	Insights      string   `json:"insights"`
}

// Service implements discovery feeds, explore, trending cache/fallback, writer recommendations, and search.
type Service struct {
	queries         db.Querier
	redis           *redis.Client
	refresher       *TrendingRefresher
	s3PublicBaseURL string
	logger          *slog.Logger
	now             func() time.Time
}

// NewService constructs a discovery Service.
func NewService(queries db.Querier, redisClient *redis.Client, s3PublicBaseURL string, logger *slog.Logger) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	refresher := NewTrendingRefresher(queries, redisClient, logger)
	return &Service{
		queries:         queries,
		redis:           redisClient,
		refresher:       refresher,
		s3PublicBaseURL: strings.TrimRight(strings.TrimSpace(s3PublicBaseURL), "/"),
		logger:          logger,
		now:             func() time.Time { return time.Now().UTC() },
	}
}

// WithClock overrides the clock used for anchor timestamps and fallback computedAt.
func (s *Service) WithClock(now func() time.Time) {
	if now != nil {
		s.now = now
		if s.refresher != nil {
			s.refresher.WithClock(now)
		}
	}
}

// GetForYouFeed returns ranked published poems tailored to viewer languages or an explicit language filter.
func (s *Service) GetForYouFeed(ctx context.Context, viewer *auth.Principal, in ForYouInput) (PoemListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	if s.queries == nil {
		return PoemListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	langFilter, errResp := s.validateOptionalLanguage(ctx, in.Language)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	cursor, errResp := DecodeForYouCursor(in.Cursor)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	anchorTS := s.now().UTC()
	if cursor != nil {
		anchorTS = cursor.Anchor.UTC()
	}

	viewerID := principalViewerID(viewer)
	primaryLang, selectedLangs := resolveForYouLanguages(viewer, langFilter)
	langParam := toNullableText(langFilter)

	orderedIDs := make([]uuid.UUID, 0, int(limit))
	var nextCursor string
	var hasMore bool

	if cursor == nil || cursor.Phase == forYouPhaseHot {
		var cursorScore pgtype.Float8
		var cursorID uuid.NullUUID
		if cursor != nil && cursor.Score != nil && cursor.ID != nil {
			cursorScore = pgtype.Float8{Float64: *cursor.Score, Valid: true}
			cursorID = uuid.NullUUID{UUID: *cursor.ID, Valid: true}
		}

		var hotRows []db.ListForYouHotPoemsRow
		var err error
		if cursor == nil || cursor.Score == nil || *cursor.Score >= forYouFastMinScore {
			fastRows, fastErr := s.queries.ListForYouHotPoemsFast(ctx, db.ListForYouHotPoemsFastParams{
				PrimaryLang:   primaryLang,
				SelectedLangs: selectedLangs,
				ViewerID:      viewerID,
				LangFilter:    langParam,
				AnchorTs:      anchorTS,
				CursorScore:   cursorScore,
				CursorID:      cursorID,
				PageLimit:     limit + 1,
			})
			if fastErr != nil {
				return PoemListResult{}, platform.Internal(fmt.Errorf("list for-you hot poems fast: %w", fastErr))
			}
			// Only trust the upper-bound pruned fast pass when it fills limit+1 rows above the guarantee floor.
			if len(fastRows) > int(limit) && fastRows[len(fastRows)-1].RankScore >= forYouFastMinScore {
				hotRows = make([]db.ListForYouHotPoemsRow, len(fastRows))
				for i, r := range fastRows {
					hotRows[i] = db.ListForYouHotPoemsRow(r)
				}
			}
		}
		if hotRows == nil {
			hotRows, err = s.queries.ListForYouHotPoems(ctx, db.ListForYouHotPoemsParams{
				PrimaryLang:   primaryLang,
				SelectedLangs: selectedLangs,
				ViewerID:      viewerID,
				LangFilter:    langParam,
				AnchorTs:      anchorTS,
				CursorScore:   cursorScore,
				CursorID:      cursorID,
				PageLimit:     limit + 1,
			})
			if err != nil {
				return PoemListResult{}, platform.Internal(fmt.Errorf("list for-you hot poems: %w", err))
			}
		}

		if len(hotRows) > int(limit) {
			hotRows = hotRows[:limit]
			for _, r := range hotRows {
				orderedIDs = append(orderedIDs, r.ID)
			}
			last := hotRows[len(hotRows)-1]
			score := last.RankScore
			id := last.ID
			nextCursor = EncodeForYouCursor(ForYouCursor{
				Anchor: anchorTS,
				Phase:  forYouPhaseHot,
				Score:  &score,
				ID:     &id,
			})
			hasMore = true
		} else {
			for _, r := range hotRows {
				orderedIDs = append(orderedIDs, r.ID)
			}
			remaining := int(limit) - len(hotRows)
			if remaining > 0 {
				archiveRows, err := s.queries.ListForYouArchivePoems(ctx, db.ListForYouArchivePoemsParams{
					LangFilter: langParam,
					AnchorTs:   anchorTS,
					ViewerID:   viewerID,
					PageLimit:  int32(remaining + 1),
				})
				if err != nil {
					return PoemListResult{}, platform.Internal(fmt.Errorf("list for-you archive fallback: %w", err))
				}
				if len(archiveRows) > remaining {
					hasMore = true
					archiveRows = archiveRows[:remaining]
				}
				for _, r := range archiveRows {
					orderedIDs = append(orderedIDs, r.ID)
				}
				if hasMore && len(archiveRows) > 0 {
					last := archiveRows[len(archiveRows)-1]
					id := last.ID
					nextCursor = EncodeForYouCursor(ForYouCursor{
						Anchor: anchorTS,
						Phase:  forYouPhaseArchive,
						TS:     last.PublishedAt,
						ID:     &id,
					})
				}
			} else {
				probe, err := s.queries.ListForYouArchivePoems(ctx, db.ListForYouArchivePoemsParams{
					LangFilter: langParam,
					AnchorTs:   anchorTS,
					ViewerID:   viewerID,
					PageLimit:  1,
				})
				if err != nil {
					return PoemListResult{}, platform.Internal(fmt.Errorf("probe for-you archive: %w", err))
				}
				if len(probe) > 0 {
					hasMore = true
					nextCursor = EncodeForYouCursor(ForYouCursor{
						Anchor: anchorTS,
						Phase:  forYouPhaseArchive,
					})
				}
			}
		}
	} else {
		var cursorTS *time.Time
		var cursorID uuid.NullUUID
		if cursor.TS != nil && cursor.ID != nil {
			ts := cursor.TS.UTC()
			cursorTS = &ts
			cursorID = uuid.NullUUID{UUID: *cursor.ID, Valid: true}
		}

		archiveRows, err := s.queries.ListForYouArchivePoems(ctx, db.ListForYouArchivePoemsParams{
			LangFilter: langParam,
			AnchorTs:   anchorTS,
			ViewerID:   viewerID,
			CursorTs:   cursorTS,
			CursorID:   cursorID,
			PageLimit:  limit + 1,
		})
		if err != nil {
			return PoemListResult{}, platform.Internal(fmt.Errorf("list for-you archive page: %w", err))
		}
		if len(archiveRows) > int(limit) {
			hasMore = true
			archiveRows = archiveRows[:limit]
		}
		for _, r := range archiveRows {
			orderedIDs = append(orderedIDs, r.ID)
		}
		if hasMore && len(archiveRows) > 0 {
			last := archiveRows[len(archiveRows)-1]
			id := last.ID
			nextCursor = EncodeForYouCursor(ForYouCursor{
				Anchor: anchorTS,
				Phase:  forYouPhaseArchive,
				TS:     last.PublishedAt,
				ID:     &id,
			})
		}
	}

	items, errResp := s.hydratePoemsInOrder(ctx, viewerID, orderedIDs)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	return PoemListResult{
		Items: items,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

// GetFollowingFeed returns reverse-chronological poems and reposts from users followed by viewer.
func (s *Service) GetFollowingFeed(ctx context.Context, viewer auth.Principal, in FollowingInput) (FollowingListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return FollowingListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return FollowingListResult{}, errResp
	}

	if s.queries == nil {
		return FollowingListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListFollowingFeedItems(ctx, db.ListFollowingFeedItemsParams{
		ViewerID:  viewer.UserID,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return FollowingListResult{}, platform.Internal(fmt.Errorf("list following feed: %w", err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	poemIDs := make([]uuid.UUID, 0, len(rows))
	reposterIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		poemIDs = append(poemIDs, r.PoemID)
		if r.RepostedBy.Valid {
			reposterIDs = append(reposterIDs, r.RepostedBy.UUID)
		}
	}

	viewerID := uuid.NullUUID{UUID: viewer.UserID, Valid: true}
	poemMap, errResp := s.hydratePoemsMap(ctx, viewerID, poemIDs)
	if errResp != nil {
		return FollowingListResult{}, errResp
	}
	actorMap, errResp := s.hydrateActorsMap(ctx, viewerID, reposterIDs)
	if errResp != nil {
		return FollowingListResult{}, errResp
	}

	items := make([]FollowingFeedItemDTO, 0, len(rows))
	for _, r := range rows {
		poemDTO, ok := poemMap[r.PoemID]
		if !ok {
			continue
		}
		var activityAt time.Time
		if r.ActivityAt != nil {
			activityAt = *r.ActivityAt
		}
		var repostedBy *FeedActorDTO
		if r.ItemType == "repost" {
			if !r.RepostedBy.Valid {
				continue
			}
			actor, ok := actorMap[r.RepostedBy.UUID]
			if !ok {
				continue
			}
			actorCopy := actor
			repostedBy = &actorCopy
		}
		items = append(items, FollowingFeedItemDTO{
			Type:       r.ItemType,
			ActivityAt: activityAt,
			RepostedBy: repostedBy,
			Poem:       poemDTO,
		})
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		if last.ActivityAt != nil {
			nextCursor = platform.EncodeCursor(*last.ActivityAt, last.ItemID)
		}
	}

	return FollowingListResult{
		Items: items,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

// Explore returns published poems filtered by optional language and hashtag, sorted by popular or recent.
func (s *Service) Explore(ctx context.Context, viewer *auth.Principal, in ExploreInput) (PoemListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	if s.queries == nil {
		return PoemListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	fields := make(map[string][]string)

	sortMode := strings.ToLower(strings.TrimSpace(in.Sort))
	if sortMode == "" {
		sortMode = exploreSortPopular
	}
	if sortMode != exploreSortPopular && sortMode != exploreSortRecent {
		fields["sort"] = []string{"Must be popular or recent."}
	}

	langFilter := strings.ToLower(strings.TrimSpace(in.Language))
	if langFilter != "" {
		activeLangs, activeErr := s.loadActiveLanguages(ctx)
		if activeErr != nil {
			return PoemListResult{}, activeErr
		}
		if _, ok := activeLangs[langFilter]; !ok {
			fields["language"] = []string{"Contains an unsupported or inactive language code."}
		}
	}

	var normalizedTag string
	rawTag := strings.TrimSpace(in.Hashtag)
	if rawTag != "" {
		stripped := strings.TrimLeft(rawTag, "#")
		strippedRunes := utf8.RuneCountInString(stripped)
		if strippedRunes < 1 || strippedRunes > maxHashtagRunes {
			fields["hashtag"] = []string{"Must be between 1 and 30 characters."}
		} else {
			normalizedTag = textnorm.NormalizeTag(rawTag)
			if normalizedTag == "" {
				fields["hashtag"] = []string{"Must be between 1 and 30 characters."}
			}
		}
	}

	if len(fields) > 0 {
		return PoemListResult{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	cursor, errResp := DecodeExploreCursor(in.Cursor, sortMode)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	viewerID := principalViewerID(viewer)
	langParam := toNullableText(langFilter)
	tagParam := toNullableText(normalizedTag)

	orderedIDs := make([]uuid.UUID, 0, int(limit))
	var nextCursor string
	var hasMore bool

	if sortMode == exploreSortRecent {
		var cursorTS *time.Time
		var cursorID uuid.NullUUID
		if cursor != nil && cursor.TS != nil {
			ts := cursor.TS.UTC()
			cursorTS = &ts
			cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
		}

		rows, err := s.queries.ListExploreRecentPoems(ctx, db.ListExploreRecentPoemsParams{
			LangFilter:    langParam,
			NormalizedTag: tagParam,
			ViewerID:      viewerID,
			CursorTs:      cursorTS,
			CursorID:      cursorID,
			PageLimit:     limit + 1,
		})
		if err != nil {
			return PoemListResult{}, platform.Internal(fmt.Errorf("explore recent poems: %w", err))
		}
		if len(rows) > int(limit) {
			hasMore = true
			rows = rows[:limit]
		}
		for _, r := range rows {
			orderedIDs = append(orderedIDs, r.ID)
		}
		if hasMore && len(rows) > 0 {
			last := rows[len(rows)-1]
			nextCursor = EncodeExploreCursor(ExploreCursor{
				Sort: exploreSortRecent,
				TS:   last.PublishedAt,
				ID:   last.ID,
			})
		}
	} else {
		anchorTS := s.now().UTC()
		var cursorScore pgtype.Float8
		var cursorID uuid.NullUUID
		if cursor != nil {
			anchorTS = cursor.Anchor.UTC()
			cursorScore = pgtype.Float8{Float64: *cursor.Score, Valid: true}
			cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
		}

		rows, err := s.queries.ListExplorePopularPoems(ctx, db.ListExplorePopularPoemsParams{
			CursorScore:   cursorScore,
			CursorID:      cursorID,
			PageLimit:     limit + 1,
			AnchorTs:      anchorTS,
			LangFilter:    langParam,
			NormalizedTag: tagParam,
			ViewerID:      viewerID,
		})
		if err != nil {
			return PoemListResult{}, platform.Internal(fmt.Errorf("explore popular poems: %w", err))
		}
		if len(rows) > int(limit) {
			hasMore = true
			rows = rows[:limit]
		}
		for _, r := range rows {
			orderedIDs = append(orderedIDs, r.ID)
		}
		if hasMore && len(rows) > 0 {
			last := rows[len(rows)-1]
			score := last.PopScore
			nextCursor = EncodeExploreCursor(ExploreCursor{
				Sort:   exploreSortPopular,
				Anchor: &anchorTS,
				Score:  &score,
				ID:     last.ID,
			})
		}
	}

	items, errResp := s.hydratePoemsInOrder(ctx, viewerID, orderedIDs)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	return PoemListResult{
		Items: items,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

// GetTrending returns 24h trending hashtags and poems for a language from Redis or live SQL fallback.
func (s *Service) GetTrending(ctx context.Context, viewer *auth.Principal, in TrendingInput) (TrendingDTO, *platform.ErrorResponse) {
	if s.queries == nil {
		return TrendingDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	lang, errResp := s.validateOptionalLanguage(ctx, in.Language)
	if errResp != nil {
		return TrendingDTO{}, errResp
	}
	if lang == "" {
		if viewer != nil && viewer.PrimaryLanguage != "" {
			lang = viewer.PrimaryLanguage
		} else {
			lang = defaultLanguageCode
		}
	}

	var tagsPayload cachedTrendingTags
	var poemsPayload cachedTrendingPoems
	tagsHit := false
	poemsHit := false

	if s.redis != nil {
		vals, err := s.redis.MGet(ctx, trendingTagsKey(lang), trendingPoemsKey(lang)).Result()
		if err != nil {
			s.logger.Warn("trending_redis_read_failed", "language", lang, "error", err)
		} else if len(vals) == 2 {
			if rawTags, ok := vals[0].(string); ok && rawTags != "" {
				if err := json.Unmarshal([]byte(rawTags), &tagsPayload); err == nil {
					if tagsPayload.Hashtags == nil {
						tagsPayload.Hashtags = []TrendingHashtagDTO{}
					}
					tagsHit = true
				}
			}
			if rawPoems, ok := vals[1].(string); ok && rawPoems != "" {
				if err := json.Unmarshal([]byte(rawPoems), &poemsPayload); err == nil {
					if poemsPayload.PoemIDs == nil {
						poemsPayload.PoemIDs = []uuid.UUID{}
					}
					poemsHit = true
				}
			}
		}
	}

	computedAt := s.now().UTC()
	if !tagsHit {
		hashtags, err := s.refresher.computeHashtags(ctx, lang)
		if err != nil {
			return TrendingDTO{}, platform.Internal(err)
		}
		tagsPayload = cachedTrendingTags{
			ComputedAt: computedAt,
			Hashtags:   hashtags,
		}
		if s.redis != nil {
			if cacheErr := s.refresher.writeTagsCache(ctx, lang, tagsPayload); cacheErr != nil {
				s.logger.Warn("trending_tags_backfill_failed", "language", lang, "error", cacheErr)
			}
		}
	}

	if !poemsHit {
		poemIDs, err := s.refresher.computePoemIDs(ctx, lang)
		if err != nil {
			return TrendingDTO{}, platform.Internal(err)
		}
		poemsPayload = cachedTrendingPoems{
			ComputedAt: computedAt,
			PoemIDs:    poemIDs,
		}
		if s.redis != nil {
			if cacheErr := s.refresher.writePoemsCache(ctx, lang, poemsPayload); cacheErr != nil {
				s.logger.Warn("trending_poems_backfill_failed", "language", lang, "error", cacheErr)
			}
		}
	}

	finalComputedAt := computedAt
	if !tagsPayload.ComputedAt.IsZero() {
		finalComputedAt = tagsPayload.ComputedAt.UTC()
	} else if !poemsPayload.ComputedAt.IsZero() {
		finalComputedAt = poemsPayload.ComputedAt.UTC()
	}

	viewerID := principalViewerID(viewer)
	poemItems, errResp := s.hydratePoemsInOrder(ctx, viewerID, poemsPayload.PoemIDs)
	if errResp != nil {
		return TrendingDTO{}, errResp
	}

	return TrendingDTO{
		Language:    lang,
		WindowHours: trendingWindowHrs,
		ComputedAt:  finalComputedAt,
		Hashtags:    tagsPayload.Hashtags,
		Poems:       poemItems,
	}, nil
}

// DiscoverWriters recommends active, unfollowed, unblocked poets in the viewer's or requested languages.
func (s *Service) DiscoverWriters(ctx context.Context, viewer *auth.Principal, in DiscoverWritersInput) (WriterListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return WriterListResult{}, errResp
	}

	if s.queries == nil {
		return WriterListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	langFilter, errResp := s.validateOptionalLanguage(ctx, in.Language)
	if errResp != nil {
		return WriterListResult{}, errResp
	}

	cursor, errResp := DecodeScoreIDCursor(in.Cursor, cursorScopeWriters, "")
	if errResp != nil {
		return WriterListResult{}, errResp
	}

	primaryLang, targetLangs := resolveWriterLanguages(viewer, langFilter)
	viewerID := principalViewerID(viewer)

	var cursorScore pgtype.Float8
	var cursorID uuid.NullUUID
	if cursor != nil {
		cursorScore = pgtype.Float8{Float64: cursor.Score, Valid: true}
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListDiscoverWriters(ctx, db.ListDiscoverWritersParams{
		CursorScore: cursorScore,
		CursorID:    cursorID,
		PageLimit:   limit + 1,
		PrimaryLang: primaryLang,
		TargetLangs: targetLangs,
		ViewerID:    viewerID,
	})
	if err != nil {
		return WriterListResult{}, platform.Internal(fmt.Errorf("discover writers: %w", err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]WriterSummaryDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.writerFromDiscoverRow(r))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeScoreIDCursor(ScoreIDCursor{
			Scope: cursorScopeWriters,
			Score: last.WriterScore,
			ID:    last.ID,
		})
	}

	return WriterListResult{
		Items: items,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

// Search performs 5-language normalized FTS + trigram poem search and prefix/trigram user search.
func (s *Service) Search(ctx context.Context, viewer *auth.Principal, in SearchInput) (SearchResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return SearchResult{}, errResp
	}

	if s.queries == nil {
		return SearchResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	fields := make(map[string][]string)

	cleanQ := strings.TrimSpace(textnorm.NormalizeNFC(in.Q))
	qRunes := utf8.RuneCountInString(cleanQ)
	if qRunes < 1 || qRunes > maxSearchQueryRunes {
		fields["q"] = []string{"Must be between 1 and 100 characters."}
	}

	searchType := strings.ToLower(strings.TrimSpace(in.Type))
	if searchType == "" {
		searchType = "all"
	}
	if searchType != "all" && searchType != "poems" && searchType != "users" {
		fields["type"] = []string{"Must be all, poems, or users."}
	}

	langFilter := strings.ToLower(strings.TrimSpace(in.Language))
	if langFilter != "" {
		activeLangs, activeErr := s.loadActiveLanguages(ctx)
		if activeErr != nil {
			return SearchResult{}, activeErr
		}
		if _, ok := activeLangs[langFilter]; !ok {
			fields["language"] = []string{"Contains an unsupported or inactive language code."}
		}
	}

	if len(fields) > 0 {
		return SearchResult{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	cursor, errResp := DecodeScoreIDCursor(in.Cursor, cursorScopeSearch, searchType)
	if errResp != nil {
		return SearchResult{}, errResp
	}

	viewerID := principalViewerID(viewer)
	langParam := toNullableText(langFilter)

	normPoemQuery := textnorm.NormalizeQuery(langFilter, cleanQ)
	userQueryRaw := strings.TrimSpace(strings.TrimLeft(cleanQ, "@"))
	userQuery := lowerUserQuery(userQueryRaw)
	userPrefix := escapeLikePrefix(userQuery)

	var cursorScore pgtype.Float8
	var cursorID uuid.NullUUID
	if cursor != nil {
		cursorScore = pgtype.Float8{Float64: cursor.Score, Valid: true}
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	out := SearchResult{
		Data: SearchResultDTO{
			Poems: []poems.PoemDTO{},
			Users: []WriterSummaryDTO{},
		},
	}

	switch searchType {
	case "poems":
		items, pagination, errResp := s.searchPoemsPage(ctx, viewerID, normPoemQuery, langParam, cursorScore, cursorID, limit, searchType)
		if errResp != nil {
			return SearchResult{}, errResp
		}
		out.Data.Poems = items
		out.Pagination = pagination

	case "users":
		users, pagination, errResp := s.searchUsersPage(ctx, viewerID, userQuery, userPrefix, langParam, cursorScore, cursorID, limit, true)
		if errResp != nil {
			return SearchResult{}, errResp
		}
		out.Data.Users = users
		out.Data.HasMoreUsers = pagination.HasMore
		out.Pagination = pagination

	case "all":
		if cursor == nil && userQuery != "" {
			userLimit := min(limit, searchAllUserLimit)
			users, userPagination, errResp := s.searchUsersPage(ctx, viewerID, userQuery, userPrefix, langParam, pgtype.Float8{}, uuid.NullUUID{}, userLimit, false)
			if errResp != nil {
				return SearchResult{}, errResp
			}
			out.Data.Users = users
			out.Data.HasMoreUsers = userPagination.HasMore
		}
		items, pagination, errResp := s.searchPoemsPage(ctx, viewerID, normPoemQuery, langParam, cursorScore, cursorID, limit, searchType)
		if errResp != nil {
			return SearchResult{}, errResp
		}
		out.Data.Poems = items
		out.Pagination = pagination
	}

	return out, nil
}

func (s *Service) searchPoemsPage(
	ctx context.Context,
	viewerID uuid.NullUUID,
	normQuery string,
	langParam pgtype.Text,
	cursorScore pgtype.Float8,
	cursorID uuid.NullUUID,
	limit int32,
	searchType string,
) ([]poems.PoemDTO, platform.PaginationDTO, *platform.ErrorResponse) {
	if normQuery == "" {
		return []poems.PoemDTO{}, platform.PaginationDTO{}, nil
	}

	rows, err := s.queries.SearchPoems(ctx, db.SearchPoemsParams{
		CursorScore: cursorScore,
		CursorID:    cursorID,
		PageLimit:   limit + 1,
		LangFilter:  langParam,
		NormQuery:   normQuery,
		ViewerID:    viewerID,
	})
	if err != nil {
		return nil, platform.PaginationDTO{}, platform.Internal(fmt.Errorf("search poems: %w", err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	orderedIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		orderedIDs = append(orderedIDs, r.ID)
	}

	items, errResp := s.hydratePoemsInOrder(ctx, viewerID, orderedIDs)
	if errResp != nil {
		return nil, platform.PaginationDTO{}, errResp
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeScoreIDCursor(ScoreIDCursor{
			Scope: cursorScopeSearch,
			Type:  searchType,
			Score: last.Relevance,
			ID:    last.ID,
		})
	}

	return items, platform.PaginationDTO{
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (s *Service) searchUsersPage(
	ctx context.Context,
	viewerID uuid.NullUUID,
	queryNorm string,
	queryPrefix string,
	langParam pgtype.Text,
	cursorScore pgtype.Float8,
	cursorID uuid.NullUUID,
	limit int32,
	withCursor bool,
) ([]WriterSummaryDTO, platform.PaginationDTO, *platform.ErrorResponse) {
	if queryNorm == "" {
		return []WriterSummaryDTO{}, platform.PaginationDTO{}, nil
	}

	rows, err := s.queries.SearchUsers(ctx, db.SearchUsersParams{
		CursorScore: cursorScore,
		CursorID:    cursorID,
		PageLimit:   limit + 1,
		LangFilter:  langParam,
		QueryNorm:   queryNorm,
		QueryPrefix: queryPrefix,
		ViewerID:    viewerID,
	})
	if err != nil {
		return nil, platform.PaginationDTO{}, platform.Internal(fmt.Errorf("search users: %w", err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	users := make([]WriterSummaryDTO, 0, len(rows))
	for _, r := range rows {
		users = append(users, s.writerFromSearchRow(r))
	}

	var nextCursor string
	if withCursor && hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeScoreIDCursor(ScoreIDCursor{
			Scope: cursorScopeSearch,
			Type:  "users",
			Score: last.Relevance,
			ID:    last.ID,
		})
	}

	return users, platform.PaginationDTO{
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func (s *Service) hydratePoemsInOrder(ctx context.Context, viewerID uuid.NullUUID, orderedIDs []uuid.UUID) ([]poems.PoemDTO, *platform.ErrorResponse) {
	items := make([]poems.PoemDTO, 0, len(orderedIDs))
	if len(orderedIDs) == 0 {
		return items, nil
	}

	poemMap, errResp := s.hydratePoemsMap(ctx, viewerID, orderedIDs)
	if errResp != nil {
		return nil, errResp
	}

	for _, id := range orderedIDs {
		if dto, ok := poemMap[id]; ok {
			items = append(items, dto)
		}
	}
	return items, nil
}

func (s *Service) hydratePoemsMap(ctx context.Context, viewerID uuid.NullUUID, poemIDs []uuid.UUID) (map[uuid.UUID]poems.PoemDTO, *platform.ErrorResponse) {
	uniqueIDs := dedupeUUIDs(poemIDs)
	result := make(map[uuid.UUID]poems.PoemDTO, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	rows, err := s.queries.GetDiscoveryPoemsByIDs(ctx, db.GetDiscoveryPoemsByIDsParams{
		ViewerID: viewerID,
		PoemIds:  uniqueIDs,
	})
	if err != nil {
		return nil, platform.Internal(fmt.Errorf("hydrate discovery poems: %w", err))
	}
	if len(rows) == 0 {
		return result, nil
	}

	foundIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		foundIDs = append(foundIDs, r.ID)
	}

	tagRows, err := s.queries.ListHashtagsByPoemIDs(ctx, foundIDs)
	if err != nil {
		return nil, platform.Internal(fmt.Errorf("hydrate discovery poem hashtags: %w", err))
	}
	tagsByPoem := make(map[uuid.UUID][]string, len(foundIDs))
	for _, tr := range tagRows {
		tagsByPoem[tr.PoemID] = append(tagsByPoem[tr.PoemID], tr.DisplayTag)
	}

	for _, r := range rows {
		result[r.ID] = s.discoveryRowToPoemDTO(r, tagsByPoem[r.ID])
	}
	return result, nil
}

func (s *Service) hydrateActorsMap(ctx context.Context, viewerID uuid.NullUUID, userIDs []uuid.UUID) (map[uuid.UUID]FeedActorDTO, *platform.ErrorResponse) {
	uniqueIDs := dedupeUUIDs(userIDs)
	result := make(map[uuid.UUID]FeedActorDTO, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	rows, err := s.queries.GetDiscoveryUsersByIDs(ctx, db.GetDiscoveryUsersByIDsParams{
		UserIds:  uniqueIDs,
		ViewerID: viewerID,
	})
	if err != nil {
		return nil, platform.Internal(fmt.Errorf("hydrate feed actors: %w", err))
	}

	for _, r := range rows {
		result[r.ID] = FeedActorDTO{
			ID:          r.ID,
			Username:    r.Username,
			DisplayName: r.DisplayName,
			AvatarURL:   s.optionalMediaURL(r.AvatarStorageKey),
		}
	}
	return result, nil
}

func (s *Service) discoveryRowToPoemDTO(row db.GetDiscoveryPoemsByIDsRow, tags []string) poems.PoemDTO {
	sec := slices.Clone(row.SecondaryLanguages)
	if sec == nil {
		sec = []string{}
	}
	if tags == nil {
		tags = []string{}
	}

	dto := poems.PoemDTO{
		ID: row.ID,
		Author: poems.PoemAuthorDTO{
			ID:              row.AuthorID,
			Username:        row.AuthorUsername,
			DisplayName:     row.AuthorDisplayName,
			AvatarURL:       s.optionalMediaURL(row.AuthorAvatarStorageKey),
			PrimaryLanguage: row.AuthorPrimaryLanguage,
			IsFollowing:     row.IsFollowing,
		},
		Title:              row.Title,
		Content:            row.Content,
		Language:           row.Language,
		SecondaryLanguages: sec,
		Hashtags:           tags,
		Status:             row.Status,
		ProsodyResult:      unmarshalProsody(row.ProsodyResult),
		LikesCount:         row.LikesCount,
		CommentsCount:      row.CommentsCount,
		RepostsCount:       row.RepostsCount,
		IsLiked:            row.IsLiked,
		IsReposted:         row.IsReposted,
		PublishedAt:        row.PublishedAt,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	}

	if row.AiJobID.Valid && len(row.AiResult) > 0 && row.AiAnalyzedAt != nil {
		var payload storedAIAnalysisPayload
		if err := json.Unmarshal(row.AiResult, &payload); err == nil {
			themes := payload.Themes
			if themes == nil {
				themes = []string{}
			}
			dto.AIAnalysis = &poems.PoemAIAnalysisDTO{
				Form:          payload.Form,
				Style:         payload.Style,
				Themes:        themes,
				RhymeScheme:   payload.RhymeScheme,
				Meter:         payload.Meter,
				StanzaPattern: payload.StanzaPattern,
				Insights:      payload.Insights,
				IsStale:       row.AiIsStale,
				AnalyzedAt:    *row.AiAnalyzedAt,
			}
		}
	}
	return dto
}

func (s *Service) writerFromDiscoverRow(row db.ListDiscoverWritersRow) WriterSummaryDTO {
	langs := slices.Clone(row.SelectedLanguages)
	if langs == nil {
		langs = []string{}
	}
	return WriterSummaryDTO{
		ID:                row.ID,
		Username:          row.Username,
		DisplayName:       row.DisplayName,
		AvatarURL:         s.optionalMediaURL(row.AvatarStorageKey),
		Bio:               row.Bio,
		PrimaryLanguage:   row.PrimaryLanguage,
		SelectedLanguages: langs,
		PoemsCount:        row.PoemsCount,
		FollowersCount:    row.FollowersCount,
		IsFollowing:       false,
	}
}

func (s *Service) writerFromSearchRow(row db.SearchUsersRow) WriterSummaryDTO {
	langs := slices.Clone(row.SelectedLanguages)
	if langs == nil {
		langs = []string{}
	}
	return WriterSummaryDTO{
		ID:                row.ID,
		Username:          row.Username,
		DisplayName:       row.DisplayName,
		AvatarURL:         s.optionalMediaURL(row.AvatarStorageKey),
		Bio:               row.Bio,
		PrimaryLanguage:   row.PrimaryLanguage,
		SelectedLanguages: langs,
		PoemsCount:        row.PoemsCount,
		FollowersCount:    row.FollowersCount,
		IsFollowing:       row.IsFollowing,
	}
}

func (s *Service) validateOptionalLanguage(ctx context.Context, raw string) (string, *platform.ErrorResponse) {
	lang := strings.ToLower(strings.TrimSpace(raw))
	if lang == "" {
		return "", nil
	}
	active, errResp := s.loadActiveLanguages(ctx)
	if errResp != nil {
		return "", errResp
	}
	if _, ok := active[lang]; !ok {
		return "", platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"language": {"Contains an unsupported or inactive language code."},
		})
	}
	return lang, nil
}

func (s *Service) loadActiveLanguages(ctx context.Context) (map[string]struct{}, *platform.ErrorResponse) {
	rows, err := s.queries.ListActiveLanguages(ctx)
	if err != nil {
		return nil, platform.Internal(fmt.Errorf("list active languages: %w", err))
	}
	set := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		set[r.Code] = struct{}{}
	}
	return set, nil
}

func (s *Service) optionalMediaURL(storageKey string) *string {
	u := auth.BuildMediaURL(s.s3PublicBaseURL, storageKey)
	if u == "" {
		return nil
	}
	return &u
}

func principalViewerID(viewer *auth.Principal) uuid.NullUUID {
	if viewer == nil || viewer.UserID == uuid.Nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: viewer.UserID, Valid: true}
}

func resolveForYouLanguages(viewer *auth.Principal, explicitLang string) (string, []string) {
	if explicitLang != "" {
		return explicitLang, []string{explicitLang}
	}
	if viewer == nil {
		return defaultLanguageCode, []string{defaultLanguageCode}
	}
	primary := strings.TrimSpace(viewer.PrimaryLanguage)
	if primary == "" {
		primary = defaultLanguageCode
	}
	selected := slices.Clone(viewer.SelectedLanguages)
	if len(selected) == 0 {
		selected = []string{primary}
	}
	return primary, selected
}

func resolveWriterLanguages(viewer *auth.Principal, explicitLang string) (string, []string) {
	if explicitLang != "" {
		return explicitLang, []string{explicitLang}
	}
	if viewer == nil {
		return defaultLanguageCode, []string{defaultLanguageCode}
	}
	primary := strings.TrimSpace(viewer.PrimaryLanguage)
	if primary == "" {
		primary = defaultLanguageCode
	}
	selected := slices.Clone(viewer.SelectedLanguages)
	if len(selected) == 0 {
		selected = []string{primary}
	}
	return primary, selected
}

func toNullableText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func dedupeUUIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func unmarshalProsody(raw []byte) *prosody.Result {
	if len(raw) == 0 {
		return nil
	}
	var res prosody.Result
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil
	}
	return &res
}

func lowerUserQuery(s string) string {
	if s == "" {
		return ""
	}
	if strings.ContainsRune(s, '\u0130') {
		return textnorm.LowerTurkish(s)
	}
	return strings.ToLower(s)
}

func escapeLikePrefix(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		`_`, `\_`,
	)
	return replacer.Replace(s)
}
