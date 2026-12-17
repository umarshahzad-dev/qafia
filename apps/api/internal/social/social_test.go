package social_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-social-test"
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

func TestValidationHelpers(t *testing.T) {
	t.Run("ValidateCommentContent normalizes NFC, trims, and checks rune bounds", func(t *testing.T) {
		got, fields := social.ValidateCommentContent("   Cafe\u0301 in Konya   ")
		if len(fields) > 0 {
			t.Fatalf("unexpected validation errors: %+v", fields)
		}
		if got != "Café in Konya" {
			t.Fatalf("got %q, want %q", got, "Café in Konya")
		}

		if _, fields := social.ValidateCommentContent("   "); len(fields["content"]) == 0 {
			t.Fatal("expected content error for whitespace-only comment")
		}
		if _, fields := social.ValidateCommentContent(strings.Repeat("ش", 1001)); len(fields["content"]) == 0 {
			t.Fatal("expected content error for > 1000 runes")
		}
		if _, fields := social.ValidateCommentContent(strings.Repeat("ش", 1000)); len(fields) > 0 {
			t.Fatalf("unexpected error for exact 1000 runes: %+v", fields)
		}
	})

	t.Run("ValidateCreateCommentInput validates optional parentId UUID", func(t *testing.T) {
		bad := "not-a-uuid"
		if _, fields := social.ValidateCreateCommentInput(social.CreateCommentInput{
			Content:  "Nice verse",
			ParentID: &bad,
		}); len(fields["parentId"]) == 0 {
			t.Fatal("expected parentId validation error")
		}

		nilUUID := uuid.Nil.String()
		if _, fields := social.ValidateCreateCommentInput(social.CreateCommentInput{
			Content:  "Nice verse",
			ParentID: &nilUUID,
		}); len(fields["parentId"]) == 0 {
			t.Fatal("expected parentId validation error for nil UUID")
		}

		validID, _ := uuid.NewV7()
		validStr := validID.String()
		clean, fields := social.ValidateCreateCommentInput(social.CreateCommentInput{
			Content:  "Nice verse",
			ParentID: &validStr,
		})
		if len(fields) > 0 || !clean.ParentID.Valid || clean.ParentID.UUID != validID {
			t.Fatalf("unexpected result: (%+v, %+v)", clean, fields)
		}
	})

	t.Run("ValidateCreateReportInput validates targetType, targetId, reason, and details", func(t *testing.T) {
		targetID, _ := uuid.NewV7()
		clean, fields := social.ValidateCreateReportInput(social.CreateReportInput{
			TargetType: "POEM",
			TargetID:   targetID.String(),
			Reason:     "HARASSMENT",
			Details:    "  e\u0301xtra detail  ",
		})
		if len(fields) > 0 {
			t.Fatalf("unexpected errors: %+v", fields)
		}
		if clean.TargetType != "poem" || clean.Reason != "harassment" || clean.Details != "éxtra detail" {
			t.Fatalf("unexpected normalized report: %+v", clean)
		}

		_, badFields := social.ValidateCreateReportInput(social.CreateReportInput{
			TargetType: "invalid",
			TargetID:   "bad",
			Reason:     "unknown",
			Details:    strings.Repeat("a", 501),
		})
		for _, k := range []string{"targetType", "targetId", "reason", "details"} {
			if len(badFields[k]) == 0 {
				t.Errorf("expected field error for %q, got %+v", k, badFields)
			}
		}
	})
}

func TestSocialGraphAndSafetyIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(ctx,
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

	currentNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
	}

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	authSvc.WithClock(nowFn)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)

	usersSvc := users.NewService(pool, queries, nil, noopEnqueuer{}, testS3PublicBaseURL, logger)
	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	poemsSvc.WithClock(nowFn)
	socialSvc := social.NewService(pool, queries, testS3PublicBaseURL, logger)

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
			users.RegisterRoutes(v1, usersSvc, authSvc, rateLimiter)
			poems.RegisterRoutes(v1, poemsSvc, authSvc, rateLimiter)
			social.RegisterRoutes(v1, socialSvc, authSvc, rateLimiter)
		},
	})

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode request body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = "203.0.113.50:12345"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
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
	createUser := func(username string, verified bool) testUser {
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
		now := nowFn()
		_, err = pool.Exec(ctx, `
			INSERT INTO users (
				id, email, username, display_name, password_hash, role, status,
				email_verified, age_confirmed_at, terms_accepted_at,
				interface_language, primary_language, selected_languages
			) VALUES ($1, $2, $3, $4, $5, 'user', 'active', $6, $7, $7, 'en', 'en', ARRAY['en'])
		`, id, email, username, strings.ToUpper(username[:1])+username[1:], hash, verified, now)
		if err != nil {
			t.Fatalf("insert user %s: %v", username, err)
		}
		sess, errResp := authSvc.Login(ctx, auth.LoginInput{
			Email:    email,
			Password: "super-secret-passphrase",
		}, auth.RequestMetadata{
			ClientIP:  "203.0.113.50",
			UserAgent: "social-test",
		})
		if errResp != nil {
			t.Fatalf("login %s failed: %+v", username, errResp)
		}
		return testUser{ID: id, Username: username, Token: sess.Session.AccessToken}
	}

	createPoem := func(token, title string, publish bool) poems.PoemDTO {
		t.Helper()
		rr := doReq(http.MethodPost, "/api/v1/poems", token, map[string]any{
			"title":    title,
			"content":  "The quiet light fades softly on the hill\nThe evening air is gentle, calm, and still",
			"language": "en",
			"publish":  publish,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("create poem %q status = %d, body=%s", title, rr.Code, rr.Body.String())
		}
		var env struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal poem: %v", err)
		}
		return env.Data
	}

	decodeErrorCode := func(rr *httptest.ResponseRecorder) string {
		var env platform.ErrorResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal error body (%s): %v", rr.Body.String(), err)
		}
		return env.ErrorBody.Code
	}

	unverified := createUser("unverified_social", false)
	alice := createUser("alice_social", true)
	bob := createUser("bob_social", true)
	carol := createUser("carol_social", true)
	suspended := createUser("suspended_social", true)
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspended.ID); err != nil {
		t.Fatalf("suspend user: %v", err)
	}

	t.Run("follow unfollow idempotency, lists, pagination, and auth gates", func(t *testing.T) {
		rrUnverified := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), unverified.Token, nil)
		if rrUnverified.Code != http.StatusForbidden || decodeErrorCode(rrUnverified) != platform.CodeEmailNotVerified {
			t.Fatalf("unverified follow = (%d, %s), want (403, EMAIL_NOT_VERIFIED)", rrUnverified.Code, rrUnverified.Body.String())
		}

		rrSelf := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), alice.Token, nil)
		if rrSelf.Code != http.StatusForbidden {
			t.Fatalf("self-follow = %d, want 403", rrSelf.Code)
		}

		rrMissing := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", uuid.Must(uuid.NewV7())), alice.Token, nil)
		if rrMissing.Code != http.StatusNotFound {
			t.Fatalf("missing target follow = %d, want 404", rrMissing.Code)
		}

		rrSuspended := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", suspended.ID), alice.Token, nil)
		if rrSuspended.Code != http.StatusNotFound {
			t.Fatalf("suspended target follow = %d, want 404", rrSuspended.Code)
		}

		// Follow twice -> idempotent, followersCount stays 1.
		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), alice.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("follow attempt %d = %d, body=%s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data social.FollowStateDTO `json:"data"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
				t.Fatalf("unmarshal follow state: %v", err)
			}
			if !out.Data.Following || out.Data.FollowersCount != 1 {
				t.Fatalf("follow attempt %d state = %+v, want {true, 1}", i+1, out.Data)
			}
		}

		// Carol also follows Bob so Bob has 2 followers for pagination test.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), carol.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("carol follow bob = %d, body=%s", rr.Code, rr.Body.String())
		}

		// Alice follows Carol too so Alice has 2 following.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", carol.ID), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("alice follow carol = %d, body=%s", rr.Code, rr.Body.String())
		}

		// Paginated followers list (limit=1 -> 2 pages), verify no email/passwordHash leaked.
		rrPage1 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/followers?limit=1", bob.Username), alice.Token, nil)
		if rrPage1.Code != http.StatusOK {
			t.Fatalf("followers page 1 = %d, body=%s", rrPage1.Code, rrPage1.Body.String())
		}
		if strings.Contains(rrPage1.Body.String(), "email") || strings.Contains(rrPage1.Body.String(), "passwordHash") {
			t.Fatalf("followers response leaked sensitive fields: %s", rrPage1.Body.String())
		}
		var page1 struct {
			Data       []social.UserSummaryDTO `json:"data"`
			Pagination platform.PaginationDTO  `json:"pagination"`
		}
		if err := json.Unmarshal(rrPage1.Body.Bytes(), &page1); err != nil {
			t.Fatalf("unmarshal followers page 1: %v", err)
		}
		if len(page1.Data) != 1 || !page1.Pagination.HasMore || page1.Pagination.NextCursor == "" {
			t.Fatalf("unexpected page 1: %+v", page1)
		}

		rrPage2 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/followers?limit=1&cursor=%s", bob.Username, page1.Pagination.NextCursor), alice.Token, nil)
		if rrPage2.Code != http.StatusOK {
			t.Fatalf("followers page 2 = %d, body=%s", rrPage2.Code, rrPage2.Body.String())
		}
		var page2 struct {
			Data       []social.UserSummaryDTO `json:"data"`
			Pagination platform.PaginationDTO  `json:"pagination"`
		}
		if err := json.Unmarshal(rrPage2.Body.Bytes(), &page2); err != nil {
			t.Fatalf("unmarshal followers page 2: %v", err)
		}
		if len(page2.Data) != 1 || page2.Pagination.HasMore || page2.Data[0].ID == page1.Data[0].ID {
			t.Fatalf("unexpected page 2: %+v", page2)
		}

		// Following list for Alice.
		rrFollowing := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/following?limit=10", alice.Username), carol.Token, nil)
		if rrFollowing.Code != http.StatusOK {
			t.Fatalf("following list = %d, body=%s", rrFollowing.Code, rrFollowing.Body.String())
		}
		var followingOut struct {
			Data []social.UserSummaryDTO `json:"data"`
		}
		if err := json.Unmarshal(rrFollowing.Body.Bytes(), &followingOut); err != nil {
			t.Fatalf("unmarshal following: %v", err)
		}
		if len(followingOut.Data) != 2 {
			t.Fatalf("alice following len = %d, want 2", len(followingOut.Data))
		}

		// Invalid limit / cursor checks.
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/followers?limit=51", bob.Username), "", nil); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("limit=51 = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/followers?cursor=bad-cursor", bob.Username), "", nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("bad cursor = %d, want 400", rr.Code)
		}

		// Unfollow twice -> idempotent.
		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), alice.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("unfollow %d = %d, body=%s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data social.FollowStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if out.Data.Following || out.Data.FollowersCount != 1 {
				t.Fatalf("unfollow %d state = %+v, want {false, 1}", i+1, out.Data)
			}
		}
		// Clean up remaining follows for subsequent subtests.
		_ = doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), carol.Token, nil)
		_ = doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/follow", carol.ID), alice.Token, nil)
	})

	t.Run("poem like and repost idempotency and visibility", func(t *testing.T) {
		draftPoem := createPoem(alice.Token, "Private Draft", false)
		pubPoem := createPoem(alice.Token, "Published Verse", true)

		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", pubPoem.ID), unverified.Token, nil); rr.Code != http.StatusForbidden || decodeErrorCode(rr) != platform.CodeEmailNotVerified {
			t.Fatalf("unverified poem like = %d, body=%s", rr.Code, rr.Body.String())
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/repost", pubPoem.ID), unverified.Token, nil); rr.Code != http.StatusForbidden || decodeErrorCode(rr) != platform.CodeEmailNotVerified {
			t.Fatalf("unverified poem repost = %d, body=%s", rr.Code, rr.Body.String())
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", draftPoem.ID), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("draft poem like = %d, want 404", rr.Code)
		}

		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", pubPoem.ID), bob.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("like %d = %d, body=%s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data social.LikeStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if !out.Data.Liked || out.Data.LikesCount != 1 {
				t.Fatalf("like %d = %+v, want {true, 1}", i+1, out.Data)
			}
		}

		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/repost", pubPoem.ID), bob.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("repost %d = %d, body=%s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data social.RepostStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if !out.Data.Reposted || out.Data.RepostsCount != 1 {
				t.Fatalf("repost %d = %+v, want {true, 1}", i+1, out.Data)
			}
		}

		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/poems/%s/like", pubPoem.ID), bob.Token, nil)
			var out struct {
				Data social.LikeStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusOK || out.Data.Liked || out.Data.LikesCount != 0 {
				t.Fatalf("unlike %d = (%d, %+v)", i+1, rr.Code, out.Data)
			}
		}

		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/poems/%s/repost", pubPoem.ID), bob.Token, nil)
			var out struct {
				Data social.RepostStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusOK || out.Data.Reposted || out.Data.RepostsCount != 0 {
				t.Fatalf("unrepost %d = (%d, %+v)", i+1, rr.Code, out.Data)
			}
		}
	})

	t.Run("depth-2 comments, flattening, edit, anonymize vs hard-delete, and comment likes", func(t *testing.T) {
		poemA := createPoem(alice.Token, "Poem A Comments", true)
		poemB := createPoem(alice.Token, "Poem B Comments", true)

		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poemA.ID), unverified.Token, map[string]any{
			"content": "Blocked unverified",
		}); rr.Code != http.StatusForbidden || decodeErrorCode(rr) != platform.CodeEmailNotVerified {
			t.Fatalf("unverified create comment = %d, body=%s", rr.Code, rr.Body.String())
		}

		// Create top-level comment c1 by Bob.
		rrC1 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poemA.ID), bob.Token, map[string]any{
			"content": "First top-level comment",
		})
		if rrC1.Code != http.StatusCreated {
			t.Fatalf("create c1 = %d, body=%s", rrC1.Code, rrC1.Body.String())
		}
		var c1Env struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrC1.Body.Bytes(), &c1Env)
		c1 := c1Env.Data
		if c1.ParentID != nil || c1.ReplyToUser != nil || c1.Author == nil || c1.Author.ID != bob.ID {
			t.Fatalf("unexpected c1: %+v", c1)
		}

		// Cross-poem parentId -> 404.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poemB.ID), carol.Token, map[string]any{
			"content":  "Cross poem reply",
			"parentId": c1.ID.String(),
		}); rr.Code != http.StatusNotFound {
			t.Fatalf("cross-poem parentId = %d, want 404", rr.Code)
		}

		// Reply r1 by Carol to c1 -> parentId=c1, replyToUser=nil.
		rrR1 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poemA.ID), carol.Token, map[string]any{
			"content":  "Reply to top-level",
			"parentId": c1.ID.String(),
		})
		if rrR1.Code != http.StatusCreated {
			t.Fatalf("create r1 = %d, body=%s", rrR1.Code, rrR1.Body.String())
		}
		var r1Env struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrR1.Body.Bytes(), &r1Env)
		r1 := r1Env.Data
		if r1.ParentID == nil || *r1.ParentID != c1.ID || r1.ReplyToUser != nil {
			t.Fatalf("unexpected r1: %+v", r1)
		}

		// Reply r2 by Alice targeting depth-2 r1 -> flattened parentId=c1, replyToUser=Carol.
		rrR2 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poemA.ID), alice.Token, map[string]any{
			"content":  "Reply to depth-2 reply",
			"parentId": r1.ID.String(),
		})
		if rrR2.Code != http.StatusCreated {
			t.Fatalf("create r2 = %d, body=%s", rrR2.Code, rrR2.Body.String())
		}
		var r2Env struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrR2.Body.Bytes(), &r2Env)
		r2 := r2Env.Data
		if r2.ParentID == nil || *r2.ParentID != c1.ID || r2.ReplyToUser == nil || r2.ReplyToUser.ID != carol.ID {
			t.Fatalf("unexpected flattened r2: %+v", r2)
		}

		// Depth-2 reply cannot list replies -> 404.
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/comments/%s/replies", r1.ID), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("replies on depth-2 = %d, want 404", rr.Code)
		}

		// List replies ASC with pagination limit=1.
		rrRep1 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/comments/%s/replies?limit=1", c1.ID), alice.Token, nil)
		if rrRep1.Code != http.StatusOK {
			t.Fatalf("list replies page 1 = %d, body=%s", rrRep1.Code, rrRep1.Body.String())
		}
		var rep1 struct {
			Data       []social.CommentDTO    `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		_ = json.Unmarshal(rrRep1.Body.Bytes(), &rep1)
		if len(rep1.Data) != 1 || rep1.Data[0].ID != r1.ID || !rep1.Pagination.HasMore {
			t.Fatalf("unexpected replies page 1: %+v", rep1)
		}

		rrRep2 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/comments/%s/replies?limit=1&cursor=%s", c1.ID, rep1.Pagination.NextCursor), alice.Token, nil)
		var rep2 struct {
			Data       []social.CommentDTO    `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		_ = json.Unmarshal(rrRep2.Body.Bytes(), &rep2)
		if len(rep2.Data) != 1 || rep2.Data[0].ID != r2.ID || rep2.Pagination.HasMore {
			t.Fatalf("unexpected replies page 2: %+v", rep2)
		}

		// Edit comment: non-owner -> 403, owner -> 200.
		if rr := doReq(http.MethodPatch, fmt.Sprintf("/api/v1/comments/%s", c1.ID), carol.Token, map[string]any{"content": "hijack"}); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner edit comment = %d, want 403", rr.Code)
		}
		rrEdit := doReq(http.MethodPatch, fmt.Sprintf("/api/v1/comments/%s", c1.ID), bob.Token, map[string]any{"content": "Edited top-level"})
		if rrEdit.Code != http.StatusOK {
			t.Fatalf("owner edit comment = %d, body=%s", rrEdit.Code, rrEdit.Body.String())
		}

		// Like comment c1 by Alice & Carol.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/comments/%s/like", c1.ID), unverified.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("unverified comment like = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/comments/%s/like", c1.ID), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("alice comment like = %d, body=%s", rr.Code, rr.Body.String())
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/comments/%s/like", c1.ID), carol.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("carol comment like = %d, body=%s", rr.Code, rr.Body.String())
		}

		// Non-owner / non-poem-author delete -> 403.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/comments/%s", r1.ID), bob.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner/non-poem-author delete = %d, want 403", rr.Code)
		}

		// Delete top-level c1 (has 2 replies) -> anonymized, likes cleared, poem.commentsCount still 3.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/comments/%s", c1.ID), bob.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("anonymize c1 = %d, body=%s", rr.Code, rr.Body.String())
		}
		rrTop := doReq(http.MethodGet, fmt.Sprintf("/api/v1/poems/%s/comments", poemA.ID), "", nil)
		var topOut struct {
			Data []social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrTop.Body.Bytes(), &topOut)
		if len(topOut.Data) != 1 || !topOut.Data[0].IsDeletedAuthor || topOut.Data[0].Author != nil || topOut.Data[0].Content != "[deleted]" || topOut.Data[0].LikesCount != 0 || topOut.Data[0].RepliesCount != 2 {
			t.Fatalf("unexpected anonymized c1: %+v", topOut.Data)
		}

		// Editing or liking anonymized comment -> 404.
		if rr := doReq(http.MethodPatch, fmt.Sprintf("/api/v1/comments/%s", c1.ID), bob.Token, map[string]any{"content": "revive"}); rr.Code != http.StatusNotFound {
			t.Fatalf("edit anonymized comment = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/comments/%s/like", c1.ID), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("like anonymized comment = %d, want 404", rr.Code)
		}

		// Poem author (Alice) deletes reply r1 -> hard delete, c1.repliesCount=1, poem.commentsCount=2.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/comments/%s", r1.ID), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("poem author delete r1 = %d, body=%s", rr.Code, rr.Body.String())
		}
		var commentsCount int32
		if err := pool.QueryRow(ctx, `SELECT comments_count FROM poems WHERE id = $1`, poemA.ID).Scan(&commentsCount); err != nil {
			t.Fatalf("query poem comments_count: %v", err)
		}
		if commentsCount != 2 {
			t.Fatalf("poem comments_count = %d, want 2", commentsCount)
		}

		// Delete r2 -> c1 becomes leaf, then Alice deletes c1 -> poem.commentsCount=0.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/comments/%s", r2.ID), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("delete r2 = %d", rr.Code)
		}
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/comments/%s", c1.ID), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("delete empty anonymized c1 = %d", rr.Code)
		}
		if err := pool.QueryRow(ctx, `SELECT comments_count FROM poems WHERE id = $1`, poemA.ID).Scan(&commentsCount); err != nil {
			t.Fatalf("query poem comments_count: %v", err)
		}
		if commentsCount != 0 {
			t.Fatalf("final poem comments_count = %d, want 0", commentsCount)
		}
	})

	t.Run("bidirectional blocks, follow severing, cross-module visibility, and reports", func(t *testing.T) {
		bobPoem := createPoem(bob.Token, "Bob Public Poem", true)
		carolPoem := createPoem(carol.Token, "Carol Public Poem", true)

		// Bob creates a public collection containing Bob's poem.
		rrCol := doReq(http.MethodPost, "/api/v1/collections", bob.Token, map[string]any{
			"name":     "Bob Chapbook",
			"isPublic": true,
		})
		if rrCol.Code != http.StatusCreated {
			t.Fatalf("create bob collection = %d, body=%s", rrCol.Code, rrCol.Body.String())
		}
		var colEnv struct {
			Data poems.CollectionDTO `json:"data"`
		}
		_ = json.Unmarshal(rrCol.Body.Bytes(), &colEnv)

		// Bob comments on Carol's poem; Alice replies to Bob's comment; then Carol views replies after Alice blocks Bob.
		rrBobComment := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", carolPoem.ID), bob.Token, map[string]any{
			"content": "Bob top-level on Carol",
		})
		var bobCommentEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrBobComment.Body.Bytes(), &bobCommentEnv)

		rrAliceComment := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", carolPoem.ID), alice.Token, map[string]any{
			"content": "Alice top-level on Carol",
		})
		var aliceTopEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrAliceComment.Body.Bytes(), &aliceTopEnv)

		rrBobReply := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", carolPoem.ID), bob.Token, map[string]any{
			"content":  "Bob reply to Alice",
			"parentId": aliceTopEnv.Data.ID.String(),
		})
		var bobReplyEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrBobReply.Body.Bytes(), &bobReplyEnv)

		rrCarolReplyToBob := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", carolPoem.ID), carol.Token, map[string]any{
			"content":  "Carol replying to Bob's reply",
			"parentId": bobReplyEnv.Data.ID.String(),
		})
		if rrCarolReplyToBob.Code != http.StatusCreated {
			t.Fatalf("carol reply to bob = %d, body=%s", rrCarolReplyToBob.Code, rrCarolReplyToBob.Body.String())
		}

		// Mutual follows between Alice and Bob, plus Bob follows Carol.
		_ = doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", bob.ID), alice.Token, nil)
		_ = doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token, nil)
		_ = doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", carol.ID), bob.Token, nil)

		// Self-block -> 403; missing target block -> 404.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/block", alice.ID), alice.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("self-block = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/block", uuid.Must(uuid.NewV7())), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("missing user block = %d, want 404", rr.Code)
		}

		// Alice blocks Bob -> severs mutual follows atomically.
		rrBlock := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/block", bob.ID), alice.Token, nil)
		if rrBlock.Code != http.StatusOK {
			t.Fatalf("block bob = %d, body=%s", rrBlock.Code, rrBlock.Body.String())
		}
		var aliceFollowers, aliceFollowing, bobFollowers, bobFollowing int32
		_ = pool.QueryRow(ctx, `SELECT followers_count, following_count FROM users WHERE id = $1`, alice.ID).Scan(&aliceFollowers, &aliceFollowing)
		_ = pool.QueryRow(ctx, `SELECT followers_count, following_count FROM users WHERE id = $1`, bob.ID).Scan(&bobFollowers, &bobFollowing)
		if aliceFollowers != 0 || aliceFollowing != 0 || bobFollowers != 0 || bobFollowing != 1 {
			t.Fatalf("unexpected counts after block: alice=(%d,%d) bob=(%d,%d)", aliceFollowers, aliceFollowing, bobFollowers, bobFollowing)
		}

		// GET /users/me/blocks lists Bob.
		rrBlocks := doReq(http.MethodGet, "/api/v1/users/me/blocks", alice.Token, nil)
		if rrBlocks.Code != http.StatusOK {
			t.Fatalf("list blocks = %d, body=%s", rrBlocks.Code, rrBlocks.Body.String())
		}
		var blocksOut struct {
			Data []social.BlockedUserDTO `json:"data"`
		}
		_ = json.Unmarshal(rrBlocks.Body.Bytes(), &blocksOut)
		if len(blocksOut.Data) != 1 || blocksOut.Data[0].ID != bob.ID {
			t.Fatalf("unexpected blocks list: %+v", blocksOut.Data)
		}

		// Bidirectional block visibility checks across users, poems, collections, social.
		for _, tc := range []struct {
			name   string
			method string
			path   string
			token  string
		}{
			{"users profile blocker->blocked", http.MethodGet, "/api/v1/users/" + bob.Username, alice.Token},
			{"users profile blocked->blocker", http.MethodGet, "/api/v1/users/" + alice.Username, bob.Token},
			{"user poems blocked", http.MethodGet, "/api/v1/users/" + bob.Username + "/poems", alice.Token},
			{"user collections blocked", http.MethodGet, "/api/v1/users/" + bob.Username + "/collections", alice.Token},
			{"collection detail blocked", http.MethodGet, fmt.Sprintf("/api/v1/collections/%s", colEnv.Data.ID), alice.Token},
			{"poem get blocked", http.MethodGet, fmt.Sprintf("/api/v1/poems/%s", bobPoem.ID), alice.Token},
			{"poem like blocked", http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", bobPoem.ID), alice.Token},
			{"poem repost blocked", http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/repost", bobPoem.ID), alice.Token},
			{"poem comments blocked", http.MethodGet, fmt.Sprintf("/api/v1/poems/%s/comments", bobPoem.ID), alice.Token},
			{"followers list blocked", http.MethodGet, "/api/v1/users/" + bob.Username + "/followers", alice.Token},
			{"following list blocked", http.MethodGet, "/api/v1/users/" + bob.Username + "/following", alice.Token},
			{"follow blocked target", http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token},
		} {
			rr := doReq(tc.method, tc.path, tc.token, nil)
			if rr.Code != http.StatusNotFound {
				t.Errorf("%s: got %d, want 404 (body=%s)", tc.name, rr.Code, rr.Body.String())
			}
		}

		// Carol's followers list excludes Bob when viewed by Alice.
		rrCarolFollowers := doReq(http.MethodGet, "/api/v1/users/"+carol.Username+"/followers", alice.Token, nil)
		var carolFollowers struct {
			Data []social.UserSummaryDTO `json:"data"`
		}
		_ = json.Unmarshal(rrCarolFollowers.Body.Bytes(), &carolFollowers)
		if len(carolFollowers.Data) != 0 {
			t.Fatalf("expected Bob excluded from Carol's followers for Alice, got %+v", carolFollowers.Data)
		}

		// Alice viewing replies on aliceTopEnv sees Carol's reply with ReplyToUser == nil (because Bob is blocked).
		rrAliceReplies := doReq(http.MethodGet, fmt.Sprintf("/api/v1/comments/%s/replies", aliceTopEnv.Data.ID), alice.Token, nil)
		var aliceReplies struct {
			Data []social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrAliceReplies.Body.Bytes(), &aliceReplies)
		if len(aliceReplies.Data) != 1 || aliceReplies.Data[0].Author == nil || aliceReplies.Data[0].Author.ID != carol.ID || aliceReplies.Data[0].ReplyToUser != nil {
			t.Fatalf("expected Bob's reply excluded and Carol's ReplyToUser omitted, got %+v", aliceReplies.Data)
		}

		// Reports: unverified -> 403, self -> 422, missing -> 404, valid (even on blocked target!) -> 201.
		if rr := doReq(http.MethodPost, "/api/v1/reports", unverified.Token, map[string]any{
			"targetType": "user",
			"targetId":   bob.ID.String(),
			"reason":     "spam",
		}); rr.Code != http.StatusForbidden {
			t.Fatalf("unverified report = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/reports", alice.Token, map[string]any{
			"targetType": "user",
			"targetId":   alice.ID.String(),
			"reason":     "harassment",
		}); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("self report = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/reports", alice.Token, map[string]any{
			"targetType": "poem",
			"targetId":   uuid.Must(uuid.NewV7()).String(),
			"reason":     "spam",
		}); rr.Code != http.StatusNotFound {
			t.Fatalf("missing poem report = %d, want 404", rr.Code)
		}

		for _, rep := range []map[string]any{
			{"targetType": "user", "targetId": bob.ID.String(), "reason": "harassment", "details": "Abusive messages"},
			{"targetType": "poem", "targetId": bobPoem.ID.String(), "reason": "copyright", "details": "Copied verse"},
			{"targetType": "comment", "targetId": bobCommentEnv.Data.ID.String(), "reason": "spam"},
		} {
			rr := doReq(http.MethodPost, "/api/v1/reports", alice.Token, rep)
			if rr.Code != http.StatusCreated {
				t.Fatalf("create report %+v = %d, body=%s", rep, rr.Code, rr.Body.String())
			}
			var out struct {
				Data social.ReportDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if out.Data.Status != "open" || out.Data.ID == uuid.Nil {
				t.Fatalf("unexpected report DTO: %+v", out.Data)
			}
		}

		// Idempotent unblock (twice).
		for i := 0; i < 2; i++ {
			rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/block", bob.ID), alice.Token, nil)
			var out struct {
				Data social.BlockStateDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if rr.Code != http.StatusOK || out.Data.Blocked {
				t.Fatalf("unblock %d = (%d, %+v)", i+1, rr.Code, out.Data)
			}
		}
		_ = doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/follow", carol.ID), bob.Token, nil)
	})

	t.Run("parallel-load concurrency and deadlock tests", func(t *testing.T) {
		poem := createPoem(alice.Token, "Concurrency Test Poem", true)
		rrC := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poem.ID), bob.Token, map[string]any{
			"content": "Concurrent target comment",
		})
		var cEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrC.Body.Bytes(), &cEnv)
		commentID := cEnv.Data.ID

		// (a) 20-goroutine parallel identical bursts for follow, poem like, poem repost, comment like.
		runBurst := func(fn func()) {
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := 0; i < 20; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					fn()
				}()
			}
			close(start)
			wg.Wait()
		}

		runBurst(func() {
			if _, errResp := socialSvc.FollowUser(ctx, bob.ID, alice.ID); errResp != nil {
				t.Errorf("concurrent FollowUser error: %+v", errResp)
			}
		})
		runBurst(func() {
			if _, errResp := socialSvc.LikePoem(ctx, bob.ID, poem.ID); errResp != nil {
				t.Errorf("concurrent LikePoem error: %+v", errResp)
			}
		})
		runBurst(func() {
			if _, errResp := socialSvc.RepostPoem(ctx, bob.ID, poem.ID); errResp != nil {
				t.Errorf("concurrent RepostPoem error: %+v", errResp)
			}
		})
		runBurst(func() {
			if _, errResp := socialSvc.LikeComment(ctx, alice.ID, commentID); errResp != nil {
				t.Errorf("concurrent LikeComment error: %+v", errResp)
			}
		})

		// Mixed toggle bursts (10 likes + 10 unlikes concurrently) across 20 goroutines.
		var wgToggle sync.WaitGroup
		startToggle := make(chan struct{})
		for i := 0; i < 20; i++ {
			wgToggle.Add(1)
			like := i%2 == 0
			go func(doLike bool) {
				defer wgToggle.Done()
				<-startToggle
				if doLike {
					if _, errResp := socialSvc.LikePoem(ctx, carol.ID, poem.ID); errResp != nil {
						t.Errorf("toggle LikePoem: %+v", errResp)
					}
				} else {
					if _, errResp := socialSvc.UnlikePoem(ctx, carol.ID, poem.ID); errResp != nil {
						t.Errorf("toggle UnlikePoem: %+v", errResp)
					}
				}
			}(like)
		}
		close(startToggle)
		wgToggle.Wait()

		var likesCount, repostsCount, commentLikesCount int32
		var actualPoemLikes, actualReposts, actualCommentLikes int32
		_ = pool.QueryRow(ctx, `SELECT likes_count, reposts_count FROM poems WHERE id = $1`, poem.ID).Scan(&likesCount, &repostsCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM poem_likes WHERE poem_id = $1`, poem.ID).Scan(&actualPoemLikes)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM reposts WHERE poem_id = $1`, poem.ID).Scan(&actualReposts)
		_ = pool.QueryRow(ctx, `SELECT likes_count FROM comments WHERE id = $1`, commentID).Scan(&commentLikesCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM comment_likes WHERE comment_id = $1`, commentID).Scan(&actualCommentLikes)
		if likesCount != actualPoemLikes || repostsCount != actualReposts || commentLikesCount != actualCommentLikes {
			t.Fatalf("counter drift detected: likes=(%d,%d) reposts=(%d,%d) commentLikes=(%d,%d)",
				likesCount, actualPoemLikes, repostsCount, actualReposts, commentLikesCount, actualCommentLikes)
		}

		// (b) Concurrent mutual follows (A->B, B->A) + simultaneous block across 10 iterations -> zero deadlocks.
		for iter := 0; iter < 10; iter++ {
			_, _ = socialSvc.UnblockUser(ctx, alice.ID, bob.ID)
			_, _ = socialSvc.UnblockUser(ctx, bob.ID, alice.ID)
			_, _ = socialSvc.UnfollowUser(ctx, alice.ID, bob.ID)
			_, _ = socialSvc.UnfollowUser(ctx, bob.ID, alice.ID)

			var wg sync.WaitGroup
			start := make(chan struct{})
			wg.Add(3)
			go func() {
				defer wg.Done()
				<-start
				if _, errResp := socialSvc.FollowUser(ctx, alice.ID, bob.ID); errResp != nil && errResp.GetStatus() != http.StatusNotFound {
					t.Errorf("iter %d A->B follow error: %+v", iter, errResp)
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				if _, errResp := socialSvc.FollowUser(ctx, bob.ID, alice.ID); errResp != nil && errResp.GetStatus() != http.StatusNotFound {
					t.Errorf("iter %d B->A follow error: %+v", iter, errResp)
				}
			}()
			go func() {
				defer wg.Done()
				<-start
				if _, errResp := socialSvc.BlockUser(ctx, alice.ID, bob.ID); errResp != nil {
					t.Errorf("iter %d block error: %+v", iter, errResp)
				}
			}()
			close(start)
			wg.Wait()

			var actualFollows int32
			_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM follows WHERE (follower_id = $1 AND following_id = $2) OR (follower_id = $2 AND following_id = $1)`, alice.ID, bob.ID).Scan(&actualFollows)
			if actualFollows != 0 {
				t.Fatalf("iter %d expected 0 mutual follows after block, got %d", iter, actualFollows)
			}
		}
		_, _ = socialSvc.UnblockUser(ctx, alice.ID, bob.ID)

		var aliceFing, aliceFers, actualAliceFing, actualAliceFers int32
		_ = pool.QueryRow(ctx, `SELECT following_count, followers_count FROM users WHERE id = $1`, alice.ID).Scan(&aliceFing, &aliceFers)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM follows WHERE follower_id = $1`, alice.ID).Scan(&actualAliceFing)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM follows WHERE following_id = $1`, alice.ID).Scan(&actualAliceFers)
		if aliceFing != actualAliceFing || aliceFers != actualAliceFers {
			t.Fatalf("user follow counter drift: got (%d,%d), actual (%d,%d)", aliceFing, aliceFers, actualAliceFing, actualAliceFers)
		}

		// (c) Concurrent reply creation + parent deletion preserves thread consistency and exact counts.
		for iter := 0; iter < 5; iter++ {
			parent, errResp := socialSvc.CreateComment(ctx, bob.ID, poem.ID, social.CreateCommentInput{
				Content: fmt.Sprintf("Parent iter %d", iter),
			})
			if errResp != nil {
				t.Fatalf("create parent iter %d: %+v", iter, errResp)
			}
			parentStr := parent.ID.String()

			var wg sync.WaitGroup
			start := make(chan struct{})
			for g := 0; g < 6; g++ {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					<-start
					if idx == 0 {
						if delErr := socialSvc.DeleteComment(ctx, bob.ID, parent.ID); delErr != nil && delErr.GetStatus() != http.StatusNotFound {
							t.Errorf("iter %d delete parent error: %+v", iter, delErr)
						}
						return
					}
					if _, repErr := socialSvc.CreateComment(ctx, carol.ID, poem.ID, social.CreateCommentInput{
						Content:  fmt.Sprintf("Reply %d", idx),
						ParentID: &parentStr,
					}); repErr != nil && repErr.GetStatus() != http.StatusNotFound {
						t.Errorf("iter %d reply error: %+v", iter, repErr)
					}
				}(g)
			}
			close(start)
			wg.Wait()

			var storedCommentsCount, actualCommentsCount int32
			_ = pool.QueryRow(ctx, `SELECT comments_count FROM poems WHERE id = $1`, poem.ID).Scan(&storedCommentsCount)
			_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM comments WHERE poem_id = $1`, poem.ID).Scan(&actualCommentsCount)
			if storedCommentsCount != actualCommentsCount {
				t.Fatalf("iter %d poem comments_count=%d != actual=%d", iter, storedCommentsCount, actualCommentsCount)
			}

			var storedReplies, actualReplies int32
			err := pool.QueryRow(ctx, `SELECT replies_count FROM comments WHERE id = $1`, parent.ID).Scan(&storedReplies)
			if err == nil {
				_ = pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM comments WHERE parent_id = $1`, parent.ID).Scan(&actualReplies)
				if storedReplies != actualReplies {
					t.Fatalf("iter %d parent replies_count=%d != actual=%d", iter, storedReplies, actualReplies)
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("query parent replies_count: %v", err)
			}
		}
	})

	t.Run("social write and read rate limits return 429 with Retry-After", func(t *testing.T) {
		rateUser := createUser("ratelimit_social", true)
		poem := createPoem(alice.Token, "Rate Limit Poem", true)

		for i := 0; i < 60; i++ {
			rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", poem.ID), rateUser.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("write request %d = %d, want 200 (body=%s)", i+1, rr.Code, rr.Body.String())
			}
		}
		rrWrite429 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", poem.ID), rateUser.Token, nil)
		if rrWrite429.Code != http.StatusTooManyRequests || decodeErrorCode(rrWrite429) != platform.CodeRateLimited || rrWrite429.Header().Get("Retry-After") == "" {
			t.Fatalf("61st write request = (%d, %s, Retry-After=%q), want 429 RATE_LIMITED",
				rrWrite429.Code, rrWrite429.Body.String(), rrWrite429.Header().Get("Retry-After"))
		}

		for i := 0; i < 60; i++ {
			rr := doReq(http.MethodGet, "/api/v1/users/me/blocks", rateUser.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("read request %d = %d, want 200 (body=%s)", i+1, rr.Code, rr.Body.String())
			}
		}
		rrRead429 := doReq(http.MethodGet, "/api/v1/users/me/blocks", rateUser.Token, nil)
		if rrRead429.Code != http.StatusTooManyRequests || decodeErrorCode(rrRead429) != platform.CodeRateLimited || rrRead429.Header().Get("Retry-After") == "" {
			t.Fatalf("61st read request = (%d, %s, Retry-After=%q), want 429 RATE_LIMITED",
				rrRead429.Code, rrRead429.Body.String(), rrRead429.Header().Get("Retry-After"))
		}
	})
}
