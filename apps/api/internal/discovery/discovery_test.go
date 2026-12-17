package discovery_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-discovery-test"
	testS3PublicBaseURL = "http://localhost:9000/qafia-media"
	testOrigin          = "http://localhost:5173"
)

type noopEnqueuer struct{}

func (noopEnqueuer) EnqueueVerificationEmail(context.Context, uuid.UUID, string, string) error {
	return nil
}
func (noopEnqueuer) EnqueuePasswordResetEmail(context.Context, uuid.UUID, string, string) error {
	return nil
}
func (noopEnqueuer) EnqueueMediaDeleteKeys(context.Context, []string) error {
	return nil
}
func (noopEnqueuer) EnqueueAIAnalysis(context.Context, uuid.UUID) error {
	return nil
}
func (noopEnqueuer) EnqueueAIGenerate(context.Context, uuid.UUID) error {
	return nil
}

func TestCursorValidation(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	id, _ := uuid.NewV7()
	score := 12.5

	t.Run("ForYouCursor round-trips hot and archive phases and rejects malformed cursors", func(t *testing.T) {
		hotToken := discovery.EncodeForYouCursor(discovery.ForYouCursor{
			Anchor: now,
			Phase:  "hot",
			Score:  &score,
			ID:     &id,
		})
		hotDecoded, errResp := discovery.DecodeForYouCursor(hotToken)
		if errResp != nil {
			t.Fatalf("unexpected decode error: %+v", errResp)
		}
		if hotDecoded.Phase != "hot" || *hotDecoded.ID != id || *hotDecoded.Score != score {
			t.Fatalf("unexpected hot cursor: %+v", hotDecoded)
		}

		archToken := discovery.EncodeForYouCursor(discovery.ForYouCursor{
			Anchor: now,
			Phase:  "archive",
		})
		archDecoded, errResp := discovery.DecodeForYouCursor(archToken)
		if errResp != nil {
			t.Fatalf("unexpected archive decode error: %+v", errResp)
		}
		if archDecoded.Phase != "archive" {
			t.Fatalf("unexpected archive cursor: %+v", archDecoded)
		}

		if _, errResp := discovery.DecodeForYouCursor("not-valid-base64!!!"); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid base64, got %+v", errResp)
		}
		badPhase := discovery.EncodeForYouCursor(discovery.ForYouCursor{
			Anchor: now,
			Phase:  "invalid",
			Score:  &score,
			ID:     &id,
		})
		if _, errResp := discovery.DecodeForYouCursor(badPhase); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid phase, got %+v", errResp)
		}
	})

	t.Run("ExploreCursor enforces matching sort mode", func(t *testing.T) {
		popToken := discovery.EncodeExploreCursor(discovery.ExploreCursor{
			Sort:   "popular",
			Anchor: &now,
			Score:  &score,
			ID:     id,
		})
		if _, errResp := discovery.DecodeExploreCursor(popToken, "popular"); errResp != nil {
			t.Fatalf("expected popular cursor to decode: %+v", errResp)
		}
		if _, errResp := discovery.DecodeExploreCursor(popToken, "recent"); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 when passing popular cursor to recent sort, got %+v", errResp)
		}
	})

	t.Run("ScoreIDCursor enforces matching scope and type", func(t *testing.T) {
		searchPoemsToken := discovery.EncodeScoreIDCursor(discovery.ScoreIDCursor{
			Scope: "search",
			Type:  "poems",
			Score: 3.25,
			ID:    id,
		})
		if _, errResp := discovery.DecodeScoreIDCursor(searchPoemsToken, "search", "poems"); errResp != nil {
			t.Fatalf("expected search poems cursor to decode: %+v", errResp)
		}
		if _, errResp := discovery.DecodeScoreIDCursor(searchPoemsToken, "search", "users"); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for mismatched search type cursor, got %+v", errResp)
		}
		if _, errResp := discovery.DecodeScoreIDCursor(searchPoemsToken, "writers", ""); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for mismatched scope cursor, got %+v", errResp)
		}
	})
}

func TestDiscoveryIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(
		ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_test"),
		postgres.WithUsername("qafia"),
		postgres.WithPassword("qafia"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(pgContainer); termErr != nil {
			t.Errorf("terminate postgres container: %v", termErr)
		}
	})

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(redisContainer); termErr != nil {
			t.Errorf("terminate redis container: %v", termErr)
		}
	})

	dbURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	if err := apidb.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("NewDBPool: %v", err)
	}
	t.Cleanup(pool.Close)

	redisClient, err := platform.NewRedisClient(ctx, redisURL)
	if err != nil {
		t.Fatalf("NewRedisClient: %v", err)
	}
	t.Cleanup(func() {
		_ = redisClient.Close()
	})

	queries := db.New(pool)
	logger := platform.NewLogger(nil)
	rateLimiter := platform.NewRateLimiter(redisClient, logger)

	currentNow := time.Now().UTC().Truncate(time.Second)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
	}
	setNow := func(ts time.Time) {
		clockMu.Lock()
		currentNow = ts.UTC()
		clockMu.Unlock()
	}
	rateLimiter.WithClock(nowFn)

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	authSvc.WithClock(nowFn)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)

	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	poemsSvc.WithClock(nowFn)

	socialSvc := social.NewService(pool, queries, testS3PublicBaseURL, logger)

	discoverySvc := discovery.NewService(queries, redisClient, testS3PublicBaseURL, logger)
	discoverySvc.WithClock(nowFn)

	refresher := discovery.NewTrendingRefresher(queries, redisClient, logger)
	refresher.WithClock(nowFn)

	cfg := platform.Config{
		AppEnv:          "development",
		AllowedOrigins:  []string{testOrigin},
		CookieSecure:    false,
		S3PublicBaseURL: testS3PublicBaseURL,
	}

	router := platform.NewRouter(platform.Dependencies{
		Config:      cfg,
		Logger:      logger,
		DB:          pool,
		Redis:       platform.RedisPinger{Client: redisClient},
		Queries:     queries,
		Metrics:     platform.NewMetrics(),
		RateLimiter: rateLimiter,
		RegisterV1: func(v1 *huma.Group) {
			auth.RegisterRoutes(v1, authSvc, rateLimiter, cfg)
			poems.RegisterRoutes(v1, poemsSvc, authSvc, rateLimiter)
			social.RegisterRoutes(v1, socialSvc, authSvc, rateLimiter)
			discovery.RegisterRoutes(v1, discoverySvc, authSvc, rateLimiter)
		},
	})

	doReq := func(method, target, token, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		if remoteAddr == "" {
			remoteAddr = "203.0.113.10:12345"
		}
		req.RemoteAddr = remoteAddr
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	type testUser struct {
		ID       uuid.UUID
		Username string
		Token    string
	}
	createUser := func(username, displayName, primary string, selected []string) testUser {
		t.Helper()
		id, err := uuid.NewV7()
		if err != nil {
			t.Fatalf("uuid.NewV7: %v", err)
		}
		email := username + "@example.com"
		hash, err := auth.HashPassword("super-secret-passphrase")
		if err != nil {
			t.Fatalf("HashPassword: %v", err)
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO users (
				id, email, username, display_name, password_hash,
				role, status, email_verified, age_confirmed_at, terms_accepted_at,
				primary_language, selected_languages
			) VALUES (
				$1, $2, $3, $4, $5,
				'user', 'active', TRUE, NOW(), NOW(),
				$6, $7
			)
		`, id, email, username, displayName, hash, primary, selected)
		if err != nil {
			t.Fatalf("insert user %s: %v", username, err)
		}
		sess, errResp := authSvc.Login(ctx, auth.LoginInput{
			Email:    email,
			Password: "super-secret-passphrase",
		}, auth.RequestMetadata{
			ClientIP:  "203.0.113.10",
			UserAgent: "discovery-test",
		})
		if errResp != nil {
			t.Fatalf("login %s failed: %+v", username, errResp)
		}
		return testUser{ID: id, Username: username, Token: sess.Session.AccessToken}
	}

	insertPoem := func(authorID uuid.UUID, title, content, lang, status string, isHidden bool, tags []string, likes, comments, reposts int32, publishedAt *time.Time) uuid.UUID {
		t.Helper()
		poemID, err := uuid.NewV7()
		if err != nil {
			t.Fatalf("uuid.NewV7: %v", err)
		}
		searchText := textnorm.NormalizeSearch(lang, title+" "+content+" "+strings.Join(tags, " "))
		_, err = pool.Exec(ctx, `
			INSERT INTO poems (
				id, author_id, title, content, language, secondary_languages,
				status, is_hidden, search_text, likes_count, comments_count, reposts_count, published_at
			) VALUES (
				$1, $2, $3, $4, $5, '{}',
				$6, $7, $8, $9, $10, $11, $12
			)
		`, poemID, authorID, title, content, lang, status, isHidden, searchText, likes, comments, reposts, publishedAt)
		if err != nil {
			t.Fatalf("insert poem %s: %v", title, err)
		}
		if status == poems.StatusPublished && !isHidden {
			_, err = pool.Exec(ctx, `UPDATE users SET poems_count = poems_count + 1 WHERE id = $1`, authorID)
			if err != nil {
				t.Fatalf("increment poems_count: %v", err)
			}
		}
		for _, rawTag := range tags {
			normTag := textnorm.NormalizeTag(rawTag)
			tagID, _ := uuid.NewV7()
			var finalTagID uuid.UUID
			err = pool.QueryRow(ctx, `
				INSERT INTO hashtags (id, normalized_tag, display_tag)
				VALUES ($1, $2, $3)
				ON CONFLICT (normalized_tag) DO UPDATE SET display_tag = hashtags.display_tag
				RETURNING id
			`, tagID, normTag, strings.TrimLeft(rawTag, "#")).Scan(&finalTagID)
			if err != nil {
				t.Fatalf("upsert hashtag %s: %v", rawTag, err)
			}
			_, err = pool.Exec(ctx, `INSERT INTO poem_hashtags (poem_id, hashtag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, poemID, finalTagID)
			if err != nil {
				t.Fatalf("insert poem_hashtags: %v", err)
			}
		}
		return poemID
	}

	// Seed core users across languages.
	viewerUR := createUser("viewer_ur", "Zara Urdu", "ur", []string{"ur", "en"})
	poetUR := createUser("mir_ghalib", "Mirza Ghalib", "ur", []string{"ur", "en"})
	poetEN := createUser("ada_en", "Ada English", "en", []string{"en"})
	poetTR := createUser("yunus_tr", "İbrahim Şair", "tr", []string{"tr", "en"})
	poetAR := createUser("nizar_ar", "أحمد القافي", "ar", []string{"ar"})
	poetBN := createUser("tagore_bn", "মযূর কবি", "bn", []string{"bn"})
	blockedPoet := createUser("blocked_poet", "Blocked Poet", "ur", []string{"ur"})
	suspendedPoet := createUser("suspended_poet", "Suspended Poet", "ur", []string{"ur"})
	zeroPoemWriter := createUser("silent_writer", "Silent Writer", "ur", []string{"ur"})
	_ = zeroPoemWriter

	_, err = pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspendedPoet.ID)
	if err != nil {
		t.Fatalf("suspend user: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, viewerUR.ID, blockedPoet.ID)
	if err != nil {
		t.Fatalf("insert block: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO follows (follower_id, following_id) VALUES ($1, $2)`, viewerUR.ID, poetUR.ID)
	if err != nil {
		t.Fatalf("insert follow: %v", err)
	}

	baseTS := currentNow
	tsRecent1 := baseTS.Add(-1 * time.Hour)
	tsRecent2 := baseTS.Add(-2 * time.Hour)
	tsRecent3 := baseTS.Add(-3 * time.Hour)
	tsArchive1 := baseTS.Add(-35 * 24 * time.Hour)
	tsArchive2 := baseTS.Add(-40 * 24 * time.Hour)

	// Hot poems
	poemURHot := insertPoem(poetUR.ID, "آسمانِ غزل", "ستاروں کے آگے جہاں اور بھی ہیں\nمحبت کی دنیا میں ساماں اور بھی ہیں", "ur", "published", false, []string{"Ghazal", "غزل"}, 5, 1, 1, &tsRecent1)
	poemENHot := insertPoem(poetEN.ID, "Morning Tide", "Quiet waves break across the silver shore\nCalling every wanderer home once more", "en", "published", false, []string{"ocean", "morning"}, 1, 0, 0, &tsRecent2)
	poemTRHot := insertPoem(poetTR.ID, "İstanbul Şiiri", "Işık süzülür Boğaz üstünden akşam\nBir başka güzeldir bu şehirde yaşam", "tr", "published", false, []string{"Şiir", "İstanbul"}, 2, 0, 0, &tsRecent2)
	poemARHot := insertPoem(poetAR.ID, "قصيدة الفجر", "أَحْمَدُ في سَكونِ الفَجرِ يَكتُبُ شِعرَهُ\nوَيَنسِجُ مِن ضَوءِ الصَباحِ قَصيدَةً", "ar", "published", false, []string{"قصيدة"}, 2, 0, 0, &tsRecent3)
	poemBNHot := insertPoem(poetBN.ID, "ময়ূর নৃত্য", "মেঘের আড়ালে ময়ূর নাচে বনে\nরঙিন পাখায় স্বপ্ন জাগে মনে", "bn", "published", false, []string{"কবিতা"}, 1, 0, 0, &tsRecent3)

	// Archive (>30d) poems
	poemURArch1 := insertPoem(poetUR.ID, "Old Monsoon", "Rain fell softly upon the courtyard stones\nEchoing forgotten verses in gentle tones", "en", "published", false, []string{"rain"}, 0, 0, 0, &tsArchive1)
	poemURArch2 := insertPoem(poetEN.ID, "Older Lantern", "A lantern flickered in the winter mist\nHolding secrets no cold wind could resist", "en", "published", false, []string{"winter"}, 0, 0, 0, &tsArchive2)

	// Hidden, draft, blocked, and suspended poems that must NEVER leak
	hiddenPoem := insertPoem(poetEN.ID, "Hidden Verse", "This hidden poem must never appear in discovery", "en", "published", true, []string{"secret"}, 50, 10, 10, &tsRecent1)
	draftPoem := insertPoem(poetEN.ID, "Draft Verse", "This draft poem must never appear in discovery", "en", "draft", false, []string{"draft"}, 50, 10, 10, nil)
	blockedPoem := insertPoem(blockedPoet.ID, "Blocked Verse", "This blocked author poem must never appear to viewer", "ur", "published", false, []string{"ghazal"}, 99, 10, 10, &tsRecent1)
	suspendedPoem := insertPoem(suspendedPoet.ID, "Suspended Verse", "This suspended author poem must never appear", "ur", "published", false, []string{"ghazal"}, 99, 10, 10, &tsRecent1)

	t.Run("R1 For You ranking, explicit language filter, anchor stability, hot->archive transition, and safety filters", func(t *testing.T) {
		// Authenticated Urdu/English viewer: Urdu followed high-engagement poem should rank #1
		rr := doReq(http.MethodGet, "/api/v1/feeds/for-you?limit=3", viewerUR.Token, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /feeds/for-you status=%d body=%s", rr.Code, rr.Body.String())
		}
		var page1 struct {
			Data       []poems.PoemDTO        `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &page1); err != nil {
			t.Fatalf("unmarshal page1: %v", err)
		}
		if len(page1.Data) != 3 || !page1.Pagination.HasMore || page1.Pagination.NextCursor == "" {
			t.Fatalf("unexpected page1 count=%d pagination=%+v", len(page1.Data), page1.Pagination)
		}
		if page1.Data[0].ID != poemURHot {
			t.Fatalf("expected Urdu followed poem %s first, got %s", poemURHot, page1.Data[0].ID)
		}

		// Publish a brand-new high-engagement poem AFTER page1 fetch; anchor_ts must prevent shifts/duplicates on page 2.
		tsFuture := baseTS.Add(1 * time.Minute)
		setNow(tsFuture)
		futurePoem := insertPoem(poetUR.ID, "Future Verse", "Published after anchor timestamp during pagination", "ur", "published", false, nil, 100, 10, 10, &tsFuture)

		seen := make(map[uuid.UUID]bool)
		for _, item := range page1.Data {
			seen[item.ID] = true
		}

		cursor := page1.Pagination.NextCursor
		for cursor != "" {
			rrNext := doReq(http.MethodGet, "/api/v1/feeds/for-you?limit=3&cursor="+url.QueryEscape(cursor), viewerUR.Token, "")
			if rrNext.Code != http.StatusOK {
				t.Fatalf("GET /feeds/for-you next status=%d body=%s", rrNext.Code, rrNext.Body.String())
			}
			var pageNext struct {
				Data       []poems.PoemDTO        `json:"data"`
				Pagination platform.PaginationDTO `json:"pagination"`
			}
			if err := json.Unmarshal(rrNext.Body.Bytes(), &pageNext); err != nil {
				t.Fatalf("unmarshal pageNext: %v", err)
			}
			for _, item := range pageNext.Data {
				if seen[item.ID] {
					t.Fatalf("duplicate poem %s across For You pagination", item.ID)
				}
				seen[item.ID] = true
			}
			if !pageNext.Pagination.HasMore {
				break
			}
			cursor = pageNext.Pagination.NextCursor
		}

		// Should have traversed all 5 hot + 2 archive poems, excluding futurePoem, hidden, draft, blocked, suspended.
		for _, wantID := range []uuid.UUID{poemURHot, poemENHot, poemTRHot, poemARHot, poemBNHot, poemURArch1, poemURArch2} {
			if !seen[wantID] {
				t.Fatalf("missing expected poem %s in full For You traversal", wantID)
			}
		}
		for _, forbidID := range []uuid.UUID{futurePoem, hiddenPoem, draftPoem, blockedPoem, suspendedPoem} {
			if seen[forbidID] {
				t.Fatalf("forbidden poem %s leaked into For You feed", forbidID)
			}
		}

		// Clean up futurePoem & restore clock so later tests stay predictable.
		_, _ = pool.Exec(ctx, `DELETE FROM poems WHERE id = $1`, futurePoem)
		setNow(baseTS)

		// Explicit ?language=ur filters strictly to Urdu poems.
		rrUR := doReq(http.MethodGet, "/api/v1/feeds/for-you?language=ur&limit=10", viewerUR.Token, "")
		if rrUR.Code != http.StatusOK {
			t.Fatalf("GET /feeds/for-you?language=ur status=%d body=%s", rrUR.Code, rrUR.Body.String())
		}
		var urRes struct {
			Data []poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrUR.Body.Bytes(), &urRes)
		if len(urRes.Data) != 1 || urRes.Data[0].ID != poemURHot {
			t.Fatalf("expected only 1 Urdu poem, got %+v", urRes.Data)
		}

		// Guest weighting favors English over Urdu/Turkish/Arabic/Bengali at equal engagement.
		rrGuest := doReq(http.MethodGet, "/api/v1/feeds/for-you?limit=10", "", "")
		if rrGuest.Code != http.StatusOK {
			t.Fatalf("guest GET /feeds/for-you status=%d body=%s", rrGuest.Code, rrGuest.Body.String())
		}
		var guestRes struct {
			Data []poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrGuest.Body.Bytes(), &guestRes)
		if len(guestRes.Data) < 7 {
			t.Fatalf("expected guest to see all 7 visible poems (incl blockedPoet for guest), got %d", len(guestRes.Data))
		}

		// Validation & cursor errors
		if rrBad := doReq(http.MethodGet, "/api/v1/feeds/for-you?language=zz", "", ""); rrBad.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for invalid language, got %d", rrBad.Code)
		}
		if rrBadLimit := doReq(http.MethodGet, "/api/v1/feeds/for-you?limit=51", "", ""); rrBadLimit.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for limit>50, got %d", rrBadLimit.Code)
		}
		if rrBadCursor := doReq(http.MethodGet, "/api/v1/feeds/for-you?cursor=bad_cursor", "", ""); rrBadCursor.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad cursor, got %d", rrBadCursor.Code)
		}
	})

	t.Run("R2 Following feed requires auth, merges poems+reposts chronologically, paginates, and filters blocks on author and reposter", func(t *testing.T) {
		if rrGuest := doReq(http.MethodGet, "/api/v1/feeds/following", "", ""); rrGuest.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for guest /feeds/following, got %d", rrGuest.Code)
		}

		// poetUR reposts poemTRHot (visible) and blockedPoem (author blocked by viewerUR -> hidden!)
		repostTRID, _ := uuid.NewV7()
		repostBlockedID, _ := uuid.NewV7()
		_, err := pool.Exec(ctx, `
			INSERT INTO reposts (id, user_id, poem_id, created_at) VALUES
			($1, $2, $3, $4),
			($5, $2, $6, $7)
		`, repostTRID, poetUR.ID, poemTRHot, baseTS.Add(-15*time.Minute),
			repostBlockedID, blockedPoem, baseTS.Add(-5*time.Minute))
		if err != nil {
			t.Fatalf("insert reposts: %v", err)
		}

		// viewerUR follows blockedPoet? Even if a follow existed, blockedPoet is filtered.
		// Also test blocking a reposter: create reposterBlocked, viewerUR follows them, reposterBlocked reposts poemENHot, then block reposterBlocked.
		reposterBlocked := createUser("reposter_blocked", "Blocked Reposter", "en", []string{"en"})
		repostByBlockedID, _ := uuid.NewV7()
		_, err = pool.Exec(ctx, `INSERT INTO follows (follower_id, following_id) VALUES ($1, $2)`, viewerUR.ID, reposterBlocked.ID)
		if err != nil {
			t.Fatalf("follow reposterBlocked: %v", err)
		}
		_, err = pool.Exec(ctx, `INSERT INTO reposts (id, user_id, poem_id, created_at) VALUES ($1, $2, $3, $4)`,
			repostByBlockedID, reposterBlocked.ID, poemENHot, baseTS.Add(-2*time.Minute))
		if err != nil {
			t.Fatalf("insert repost by reposterBlocked: %v", err)
		}
		_, err = pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, reposterBlocked.ID, viewerUR.ID)
		if err != nil {
			t.Fatalf("insert reverse block: %v", err)
		}

		rrPage1 := doReq(http.MethodGet, "/api/v1/feeds/following?limit=2", viewerUR.Token, "")
		if rrPage1.Code != http.StatusOK {
			t.Fatalf("GET /feeds/following status=%d body=%s", rrPage1.Code, rrPage1.Body.String())
		}
		var page1 struct {
			Data       []discovery.FollowingFeedItemDTO `json:"data"`
			Pagination platform.PaginationDTO           `json:"pagination"`
		}
		if err := json.Unmarshal(rrPage1.Body.Bytes(), &page1); err != nil {
			t.Fatalf("unmarshal following page1: %v", err)
		}
		if len(page1.Data) != 2 || !page1.Pagination.HasMore {
			t.Fatalf("expected 2 items + hasMore=true, got len=%d pagination=%+v", len(page1.Data), page1.Pagination)
		}
		if page1.Data[0].Type != "repost" || page1.Data[0].Poem.ID != poemTRHot || page1.Data[0].RepostedBy == nil || page1.Data[0].RepostedBy.ID != poetUR.ID {
			t.Fatalf("expected first item to be poetUR repost of poemTRHot, got %+v", page1.Data[0])
		}
		if page1.Data[1].Type != "poem" || page1.Data[1].Poem.ID != poemURHot || page1.Data[1].RepostedBy != nil {
			t.Fatalf("expected second item to be poemURHot, got %+v", page1.Data[1])
		}

		rrPage2 := doReq(http.MethodGet, "/api/v1/feeds/following?limit=2&cursor="+url.QueryEscape(page1.Pagination.NextCursor), viewerUR.Token, "")
		if rrPage2.Code != http.StatusOK {
			t.Fatalf("GET /feeds/following page2 status=%d body=%s", rrPage2.Code, rrPage2.Body.String())
		}
		var page2 struct {
			Data       []discovery.FollowingFeedItemDTO `json:"data"`
			Pagination platform.PaginationDTO           `json:"pagination"`
		}
		_ = json.Unmarshal(rrPage2.Body.Bytes(), &page2)
		if len(page2.Data) != 1 || page2.Data[0].Poem.ID != poemURArch1 || page2.Pagination.HasMore {
			t.Fatalf("expected page2 to contain poemURArch1 with hasMore=false, got %+v", page2)
		}
	})

	t.Run("R3 Explore filters by language and normalized hashtag, sorts popular vs recent, and validates cursors", func(t *testing.T) {
		rrTag := doReq(http.MethodGet, "/api/v1/explore?language=ur&hashtag="+url.QueryEscape("#غزل")+"&sort=recent&limit=10", viewerUR.Token, "")
		if rrTag.Code != http.StatusOK {
			t.Fatalf("GET /explore status=%d body=%s", rrTag.Code, rrTag.Body.String())
		}
		var tagRes struct {
			Data []poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrTag.Body.Bytes(), &tagRes)
		if len(tagRes.Data) != 1 || tagRes.Data[0].ID != poemURHot {
			t.Fatalf("expected only poemURHot for #غزل, got %+v", tagRes.Data)
		}

		// Turkish hashtag normalization with leading #
		rrTRTag := doReq(http.MethodGet, "/api/v1/explore?hashtag="+url.QueryEscape("#ŞİİR"), "", "")
		if rrTRTag.Code != http.StatusOK {
			t.Fatalf("GET /explore turkish tag status=%d body=%s", rrTRTag.Code, rrTRTag.Body.String())
		}
		var trTagRes struct {
			Data []poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrTRTag.Body.Bytes(), &trTagRes)
		if len(trTagRes.Data) != 1 || trTagRes.Data[0].ID != poemTRHot {
			t.Fatalf("expected poemTRHot for #ŞİİR, got %+v", trTagRes.Data)
		}

		// Popular pagination + sort mismatch cursor check
		rrPop := doReq(http.MethodGet, "/api/v1/explore?sort=popular&limit=2", viewerUR.Token, "")
		if rrPop.Code != http.StatusOK {
			t.Fatalf("GET /explore?sort=popular status=%d body=%s", rrPop.Code, rrPop.Body.String())
		}
		var popRes struct {
			Data       []poems.PoemDTO        `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		_ = json.Unmarshal(rrPop.Body.Bytes(), &popRes)
		if len(popRes.Data) != 2 || !popRes.Pagination.HasMore {
			t.Fatalf("expected 2 items + hasMore=true, got len=%d", len(popRes.Data))
		}
		if rrMismatch := doReq(http.MethodGet, "/api/v1/explore?sort=recent&cursor="+url.QueryEscape(popRes.Pagination.NextCursor), viewerUR.Token, ""); rrMismatch.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for sort mismatch cursor, got %d", rrMismatch.Code)
		}
		if rrBadTag := doReq(http.MethodGet, "/api/v1/explore?hashtag="+url.QueryEscape("#"), "", ""); rrBadTag.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for blank hashtag '#', got %d", rrBadTag.Code)
		}
	})

	t.Run("R4 Trending worker populates Redis keys, HTTP serves cache with live block filtering, and falls back on cache miss", func(t *testing.T) {
		if err := refresher.RefreshAll(ctx); err != nil {
			t.Fatalf("RefreshAll: %v", err)
		}

		// Verify Redis keys and 30m TTL
		for _, key := range []string{"trending:tags:ur", "trending:poems:ur"} {
			ttl, err := redisClient.TTL(ctx, key).Result()
			if err != nil || ttl <= 25*time.Minute {
				t.Fatalf("expected TTL ~30m on %s, got %v (err=%v)", key, ttl, err)
			}
		}

		// Cached read for viewerUR must exclude blockedPoem & suspendedPoem even if blockedPoem was cached!
		rrUR := doReq(http.MethodGet, "/api/v1/trending", viewerUR.Token, "")
		if rrUR.Code != http.StatusOK {
			t.Fatalf("GET /trending status=%d body=%s", rrUR.Code, rrUR.Body.String())
		}
		var trendRes struct {
			Data discovery.TrendingDTO `json:"data"`
		}
		if err := json.Unmarshal(rrUR.Body.Bytes(), &trendRes); err != nil {
			t.Fatalf("unmarshal trending: %v", err)
		}
		if trendRes.Data.Language != "ur" || trendRes.Data.WindowHours != 24 {
			t.Fatalf("unexpected trending metadata: %+v", trendRes.Data)
		}
		if len(trendRes.Data.Poems) != 1 || trendRes.Data.Poems[0].ID != poemURHot {
			t.Fatalf("expected only poemURHot after live block filtering on cached trending, got %+v", trendRes.Data.Poems)
		}
		if len(trendRes.Data.Hashtags) == 0 {
			t.Fatal("expected trending hashtags for ur")
		}

		// Cache miss fallback + backfill for English
		_ = redisClient.Del(ctx, "trending:tags:en", "trending:poems:en").Err()
		rrEN := doReq(http.MethodGet, "/api/v1/trending?language=en", "", "")
		if rrEN.Code != http.StatusOK {
			t.Fatalf("GET /trending?language=en status=%d body=%s", rrEN.Code, rrEN.Body.String())
		}
		var enRes struct {
			Data discovery.TrendingDTO `json:"data"`
		}
		_ = json.Unmarshal(rrEN.Body.Bytes(), &enRes)
		if enRes.Data.Language != "en" || len(enRes.Data.Poems) != 1 || enRes.Data.Poems[0].ID != poemENHot {
			t.Fatalf("expected fallback to return poemENHot (excluding >24h archive), got %+v", enRes.Data)
		}
		exists, _ := redisClient.Exists(ctx, "trending:poems:en").Result()
		if exists != 1 {
			t.Fatal("expected cache miss fallback to backfill trending:poems:en in Redis")
		}
	})

	t.Run("R5 Writer discovery recommends active emerging writers and excludes self, followed, blocked, suspended, and 0-poem users", func(t *testing.T) {
		emergingUR := createUser("emerging_ur", "Emerging Urdu Poet", "ur", []string{"ur"})
		_ = insertPoem(emergingUR.ID, "نیا خواب", "صبح کے اجالے میں اک نیا خواب بسا ہے", "ur", "published", false, nil, 0, 0, 0, &tsRecent1)

		rr := doReq(http.MethodGet, "/api/v1/discover/writers?limit=10", viewerUR.Token, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /discover/writers status=%d body=%s", rr.Code, rr.Body.String())
		}
		rawBody := rr.Body.String()
		if strings.Contains(rawBody, "@example.com") || strings.Contains(rawBody, "passwordHash") {
			t.Fatalf("PII leaked in discover/writers response: %s", rawBody)
		}
		var writersRes struct {
			Data []discovery.WriterSummaryDTO `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &writersRes)

		found := make(map[uuid.UUID]bool)
		for _, w := range writersRes.Data {
			found[w.ID] = true
		}
		if !found[emergingUR.ID] || !found[poetEN.ID] || !found[poetTR.ID] {
			t.Fatalf("expected emergingUR, poetEN, poetTR in writer discovery, got %+v", writersRes.Data)
		}
		for _, forbid := range []uuid.UUID{viewerUR.ID, poetUR.ID, blockedPoet.ID, suspendedPoet.ID, zeroPoemWriter.ID} {
			if found[forbid] {
				t.Fatalf("forbidden user %s appeared in writer discovery", forbid)
			}
		}
	})

	t.Run("R6 5-language normalized search across all/poems/users, block filtering, and rate limit", func(t *testing.T) {
		searchCases := []struct {
			name     string
			query    string
			lang     string
			wantPoem uuid.UUID
		}{
			{name: "english fts", query: "wanderer silver", lang: "en", wantPoem: poemENHot},
			{name: "turkish ascii fold", query: "siir istanbul isik", lang: "tr", wantPoem: poemTRHot},
			{name: "turkish dotted I", query: "İSTANBUL ŞİİR", lang: "tr", wantPoem: poemTRHot},
			{name: "urdu alef and diacritics", query: "اسمان غزل", lang: "ur", wantPoem: poemURHot},
			{name: "arabic harakat and alef", query: "احمد قصيده", lang: "ar", wantPoem: poemARHot},
			{name: "bengali nukta folding", query: "মযূর নৃত্য", lang: "bn", wantPoem: poemBNHot},
		}

		for _, tc := range searchCases {
			t.Run(tc.name, func(t *testing.T) {
				target := fmt.Sprintf("/api/v1/search?q=%s&type=poems&language=%s", url.QueryEscape(tc.query), tc.lang)
				rr := doReq(http.MethodGet, target, viewerUR.Token, "")
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s status=%d body=%s", target, rr.Code, rr.Body.String())
				}
				var res struct {
					Data discovery.SearchResultDTO `json:"data"`
				}
				_ = json.Unmarshal(rr.Body.Bytes(), &res)
				matched := false
				for _, p := range res.Data.Poems {
					if p.ID == tc.wantPoem {
						matched = true
					}
					if p.ID == blockedPoem || p.ID == hiddenPoem || p.ID == draftPoem || p.ID == suspendedPoem {
						t.Fatalf("forbidden poem %s returned in search", p.ID)
					}
				}
				if !matched {
					t.Fatalf("expected poem %s for query %q (%s), got %+v", tc.wantPoem, tc.query, tc.lang, res.Data.Poems)
				}
			})
		}

		// User search with leading @ and display name match, plus type=all user cap & page 2 empty users
		rrUsers := doReq(http.MethodGet, "/api/v1/search?q="+url.QueryEscape("@mir_ghalib")+"&type=users", viewerUR.Token, "")
		if rrUsers.Code != http.StatusOK {
			t.Fatalf("GET /search?type=users status=%d body=%s", rrUsers.Code, rrUsers.Body.String())
		}
		var userRes struct {
			Data discovery.SearchResultDTO `json:"data"`
		}
		_ = json.Unmarshal(rrUsers.Body.Bytes(), &userRes)
		if len(userRes.Data.Users) == 0 || userRes.Data.Users[0].ID != poetUR.ID || !userRes.Data.Users[0].IsFollowing {
			t.Fatalf("expected poetUR with isFollowing=true in user search, got %+v", userRes.Data.Users)
		}

		// Type=all page 1 -> users populated; page 2 -> users empty; mismatched type cursor -> 400
		extraEN1 := createUser("en_search_1", "Lantern One", "en", []string{"en"})
		extraEN2 := createUser("en_search_2", "Lantern Two", "en", []string{"en"})
		_ = insertPoem(extraEN1.ID, "Lantern Dusk", "Soft lantern light shines across the harbor tonight", "en", "published", false, nil, 0, 0, 0, &tsRecent1)
		_ = insertPoem(extraEN2.ID, "Lantern Dawn", "Bright lantern glow welcomes morning across the hill", "en", "published", false, nil, 0, 0, 0, &tsRecent2)

		rrAll1 := doReq(http.MethodGet, "/api/v1/search?q=lantern&type=all&limit=1", viewerUR.Token, "")
		if rrAll1.Code != http.StatusOK {
			t.Fatalf("GET /search?type=all status=%d body=%s", rrAll1.Code, rrAll1.Body.String())
		}
		var all1 struct {
			Data       discovery.SearchResultDTO `json:"data"`
			Pagination platform.PaginationDTO    `json:"pagination"`
		}
		_ = json.Unmarshal(rrAll1.Body.Bytes(), &all1)
		if len(all1.Data.Poems) != 1 || len(all1.Data.Users) != 1 || !all1.Data.HasMoreUsers || !all1.Pagination.HasMore {
			t.Fatalf("unexpected type=all page1 result: %+v pagination=%+v", all1.Data, all1.Pagination)
		}

		rrAll2 := doReq(http.MethodGet, "/api/v1/search?q=lantern&type=all&limit=1&cursor="+url.QueryEscape(all1.Pagination.NextCursor), viewerUR.Token, "")
		if rrAll2.Code != http.StatusOK {
			t.Fatalf("GET /search?type=all page2 status=%d body=%s", rrAll2.Code, rrAll2.Body.String())
		}
		var all2 struct {
			Data discovery.SearchResultDTO `json:"data"`
		}
		_ = json.Unmarshal(rrAll2.Body.Bytes(), &all2)
		if len(all2.Data.Users) != 0 || all2.Data.HasMoreUsers {
			t.Fatalf("expected empty users on page 2 of type=all, got %+v", all2.Data)
		}

		if rrMismatch := doReq(http.MethodGet, "/api/v1/search?q=lantern&type=users&cursor="+url.QueryEscape(all1.Pagination.NextCursor), viewerUR.Token, ""); rrMismatch.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for cursor type mismatch, got %d", rrMismatch.Code)
		}
		if rrBlank := doReq(http.MethodGet, "/api/v1/search?q=%20%20", viewerUR.Token, ""); rrBlank.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for blank q, got %d", rrBlank.Code)
		}
		if rrLong := doReq(http.MethodGet, "/api/v1/search?q="+strings.Repeat("a", 101), viewerUR.Token, ""); rrLong.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for q>100, got %d", rrLong.Code)
		}

		// RateLimitRead check: 61st guest request from a fresh IP returns 429 RATE_LIMITED with Retry-After
		rateIP := "198.51.100.77:9999"
		for i := 0; i < 60; i++ {
			rrOK := doReq(http.MethodGet, "/api/v1/trending?language=en", "", rateIP)
			if rrOK.Code != http.StatusOK {
				t.Fatalf("request %d expected 200, got %d: %s", i+1, rrOK.Code, rrOK.Body.String())
			}
		}
		rr429 := doReq(http.MethodGet, "/api/v1/trending?language=en", "", rateIP)
		if rr429.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 RATE_LIMITED on 61st request, got %d body=%s", rr429.Code, rr429.Body.String())
		}
		if rr429.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429 response")
		}
	})
}
