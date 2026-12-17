package notifications_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-notif-test"
	testS3PublicBaseURL = "http://localhost:9000/qafia-media"
	testOrigin          = "http://localhost:5173"
	testPassword        = "super-secret-passphrase"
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

type failingEmitter struct{}

func (failingEmitter) Emit(context.Context, notifications.EmitInput) error {
	return errors.New("simulated emitter outage")
}

func TestNotificationsIntegration(t *testing.T) {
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
	logger := platform.NewLogger(io.Discard)
	rateLimiter := platform.NewRateLimiter(redisClient, logger)
	sseBroker := platform.NewSSEBroker(redisClient, logger).WithHeartbeat(80 * time.Millisecond)
	notifSvc := notifications.NewService(queries, redisClient, sseBroker, testS3PublicBaseURL, logger)

	currentNow := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
	}

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	authSvc.WithClock(nowFn)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)
	authSvc.WithSSERevoker(sseBroker.RevokeUserStream)

	usersSvc := users.NewService(pool, queries, nil, noopEnqueuer{}, testS3PublicBaseURL, logger)
	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	poemsSvc.WithClock(nowFn)
	socialSvc := social.NewService(pool, queries, testS3PublicBaseURL, logger)
	socialSvc.WithEmitter(notifSvc)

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
			notifications.RegisterRoutes(v1, notifSvc, authSvc, rateLimiter)
		},
		RegisterRawV1: func(r chi.Router) {
			notifications.RegisterRawRoutes(r, sseBroker)
		},
	})

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode request body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = "203.0.113.70:12345"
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
	createUser := func(username string) testUser {
		t.Helper()
		id, err := uuid.NewV7()
		if err != nil {
			t.Fatalf("uuid.NewV7: %v", err)
		}
		email := username + "@example.com"
		hash, err := auth.HashPassword(testPassword)
		if err != nil {
			t.Fatalf("HashPassword: %v", err)
		}
		now := nowFn()
		_, err = pool.Exec(ctx, `
			INSERT INTO users (
				id, email, username, display_name, password_hash, role, status,
				email_verified, age_confirmed_at, terms_accepted_at,
				interface_language, primary_language, selected_languages
			) VALUES ($1, $2, $3, $4, $5, 'user', 'active', TRUE, $6, $6, 'en', 'en', ARRAY['en'])
		`, id, email, username, strings.ToUpper(username[:1])+username[1:], hash, now)
		if err != nil {
			t.Fatalf("insert user %s: %v", username, err)
		}
		sess, errResp := authSvc.Login(ctx, auth.LoginInput{
			Email:    email,
			Password: testPassword,
		}, auth.RequestMetadata{
			ClientIP:  "203.0.113.70",
			UserAgent: "notifications-test",
		})
		if errResp != nil {
			t.Fatalf("login %s failed: %+v", username, errResp)
		}
		return testUser{ID: id, Username: username, Token: sess.Session.AccessToken}
	}

	createPoem := func(token, title string) poems.PoemDTO {
		t.Helper()
		rr := doReq(http.MethodPost, "/api/v1/poems", token, map[string]any{
			"title":    title,
			"content":  "The quiet light fades softly on the hill\nThe evening air is gentle, calm, and still",
			"language": "en",
			"publish":  true,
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

	type listResp struct {
		Data        []notifications.NotificationDTO `json:"data"`
		UnreadCount int32                           `json:"unreadCount"`
		Pagination  platform.PaginationDTO          `json:"pagination"`
	}

	fetchList := func(token string, query string) listResp {
		t.Helper()
		rr := doReq(http.MethodGet, "/api/v1/notifications"+query, token, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /notifications%s status = %d, body=%s", query, rr.Code, rr.Body.String())
		}
		var out listResp
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal notifications list: %v", err)
		}
		return out
	}

	alice := createUser("alice_notif")
	bob := createUser("bob_notif")
	carol := createUser("carol_notif")
	dave := createUser("dave_notif")
	suspended := createUser("suspended_notif")
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspended.ID); err != nil {
		t.Fatalf("suspend user: %v", err)
	}

	t.Run("R1 emit guards, 24h dedupe, non-deduped comments/AI, and fail-open Redis", func(t *testing.T) {
		targetPoemID := uuid.Must(uuid.NewV7())
		title := "Night Ghazal"

		// Self-action suppressed.
		if err := notifSvc.Emit(ctx, notifications.EmitInput{
			RecipientID: alice.ID,
			ActorID:     &alice.ID,
			Type:        notifications.TypePoemLiked,
			TargetType:  notifications.TargetPoem,
			TargetID:    targetPoemID,
			Metadata:    notifications.NotificationMetadataDTO{PoemID: &targetPoemID, PoemTitle: &title},
		}); err != nil {
			t.Fatalf("self-action Emit: %v", err)
		}

		// Suspended actor suppressed.
		if err := notifSvc.Emit(ctx, notifications.EmitInput{
			RecipientID: alice.ID,
			ActorID:     &suspended.ID,
			Type:        notifications.TypePoemLiked,
			TargetType:  notifications.TargetPoem,
			TargetID:    targetPoemID,
		}); err != nil {
			t.Fatalf("suspended actor Emit: %v", err)
		}

		// First poem_liked succeeds; second within 24h is deduped.
		for i := 0; i < 2; i++ {
			if err := notifSvc.Emit(ctx, notifications.EmitInput{
				RecipientID: alice.ID,
				ActorID:     &bob.ID,
				Type:        notifications.TypePoemLiked,
				TargetType:  notifications.TargetPoem,
				TargetID:    targetPoemID,
				Metadata:    notifications.NotificationMetadataDTO{PoemID: &targetPoemID, PoemTitle: &title},
			}); err != nil {
				t.Fatalf("Emit poem_liked %d: %v", i, err)
			}
		}

		// comment_created and ai_job_completed are NOT deduped even with identical target.
		for i := 0; i < 2; i++ {
			if err := notifSvc.Emit(ctx, notifications.EmitInput{
				RecipientID: alice.ID,
				ActorID:     &bob.ID,
				Type:        notifications.TypeCommentCreated,
				TargetType:  notifications.TargetComment,
				TargetID:    targetPoemID,
			}); err != nil {
				t.Fatalf("Emit comment_created %d: %v", i, err)
			}
		}
		jobType := "analysis"
		for i := 0; i < 2; i++ {
			if err := notifSvc.Emit(ctx, notifications.EmitInput{
				RecipientID: alice.ID,
				ActorID:     nil,
				Type:        notifications.TypeAIJobCompleted,
				TargetType:  notifications.TargetAIJob,
				TargetID:    targetPoemID,
				Metadata:    notifications.NotificationMetadataDTO{PoemID: &targetPoemID, JobType: &jobType},
			}); err != nil {
				t.Fatalf("Emit ai_job_completed %d: %v", i, err)
			}
		}

		// Fail-open Redis outage during dedupe still inserts into Postgres.
		closedRedis, err := platform.NewRedisClient(ctx, redisURL)
		if err != nil {
			t.Fatalf("NewRedisClient for fail-open test: %v", err)
		}
		_ = closedRedis.Close()
		failOpenSvc := notifications.NewService(queries, closedRedis, nil, testS3PublicBaseURL, logger)
		if err := failOpenSvc.Emit(ctx, notifications.EmitInput{
			RecipientID: alice.ID,
			ActorID:     &carol.ID,
			Type:        notifications.TypeUserFollowed,
			TargetType:  notifications.TargetUser,
			TargetID:    carol.ID,
		}); err != nil {
			t.Fatalf("fail-open Emit: %v", err)
		}

		got := fetchList(alice.Token, "?limit=20")
		if len(got.Data) != 6 || got.UnreadCount != 6 {
			t.Fatalf("got %d notifications (unread=%d), want 6", len(got.Data), got.UnreadCount)
		}

		// Mark all read so subsequent subtests start cleanly for Alice.
		rrAll := doReq(http.MethodPost, "/api/v1/notifications/read-all", alice.Token, nil)
		if rrAll.Code != http.StatusOK {
			t.Fatalf("read-all status = %d, body=%s", rrAll.Code, rrAll.Body.String())
		}
		var allEnv struct {
			Data notifications.MarkAllNotificationsReadDTO `json:"data"`
		}
		if err := json.Unmarshal(rrAll.Body.Bytes(), &allEnv); err != nil {
			t.Fatalf("unmarshal read-all: %v", err)
		}
		if allEnv.Data.MarkedCount != 6 || allEnv.Data.UnreadCount != 0 {
			t.Fatalf("unexpected read-all response: %+v", allEnv.Data)
		}
	})

	t.Run("R8 all 6 social hooks emit post-commit and survive emitter failures", func(t *testing.T) {
		poem := createPoem(alice.Token, "Ghazal of Dusk")

		// (1) FollowUser (idempotent second follow must not emit a second time).
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("follow status = %d, body=%s", rr.Code, rr.Body.String())
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("repeat follow status = %d", rr.Code)
		}
		// Unfollow + re-follow within 24h is deduped by Redis.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("unfollow status = %d", rr.Code)
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/follow", alice.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("re-follow status = %d", rr.Code)
		}

		// (2) LikePoem (idempotent second like must not emit again).
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", poem.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("like poem status = %d", rr.Code)
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", poem.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("repeat like poem status = %d", rr.Code)
		}

		// (3) RepostPoem.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/repost", poem.ID), bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("repost poem status = %d", rr.Code)
		}

		// (4) Top-level comment by Bob on Alice's poem -> comment_created to Alice.
		rrComment := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poem.ID), bob.Token, map[string]any{
			"content": "Luminous imagery!",
		})
		if rrComment.Code != http.StatusCreated {
			t.Fatalf("create comment status = %d, body=%s", rrComment.Code, rrComment.Body.String())
		}
		var commentEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		if err := json.Unmarshal(rrComment.Body.Bytes(), &commentEnv); err != nil {
			t.Fatalf("unmarshal comment: %v", err)
		}
		bobComment := commentEnv.Data

		// (5a) Carol replies to Bob's comment on Alice's poem -> comment_replied to Bob AND comment_created to Alice.
		rrReply1 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poem.ID), carol.Token, map[string]any{
			"content":  "Agreed!",
			"parentId": bobComment.ID.String(),
		})
		if rrReply1.Code != http.StatusCreated {
			t.Fatalf("reply1 status = %d, body=%s", rrReply1.Code, rrReply1.Body.String())
		}

		// (5b) Alice comments top-level (self -> suppressed); Carol replies to Alice's comment -> comment_replied to Alice ONLY (no duplicate comment_created).
		rrAliceComment := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poem.ID), alice.Token, map[string]any{
			"content": "Thank you!",
		})
		if rrAliceComment.Code != http.StatusCreated {
			t.Fatalf("alice comment status = %d", rrAliceComment.Code)
		}
		var aliceCommentEnv struct {
			Data social.CommentDTO `json:"data"`
		}
		_ = json.Unmarshal(rrAliceComment.Body.Bytes(), &aliceCommentEnv)

		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", poem.ID), carol.Token, map[string]any{
			"content":  "You are welcome!",
			"parentId": aliceCommentEnv.Data.ID.String(),
		}); rr.Code != http.StatusCreated {
			t.Fatalf("reply to alice comment status = %d", rr.Code)
		}

		// (6) Alice likes Bob's comment -> comment_liked to Bob.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/comments/%s/like", bobComment.ID), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("like comment status = %d", rr.Code)
		}

		aliceList := fetchList(alice.Token, "?limit=20")
		if aliceList.UnreadCount != 6 || len(aliceList.Data) != 12 {
			t.Fatalf("alice unread = %d (len=%d), want (6, 12); data=%+v", aliceList.UnreadCount, len(aliceList.Data), aliceList.Data)
		}
		aliceTypes := make(map[string]int)
		for _, n := range aliceList.Data {
			if n.ReadAt != nil {
				continue
			}
			aliceTypes[n.Type]++
			if n.Actor == nil || n.Actor.Username == "" {
				t.Fatalf("expected actor summary on notification %+v", n)
			}
			if n.Type != notifications.TypeUserFollowed {
				if n.Metadata.PoemID == nil || *n.Metadata.PoemID != poem.ID || n.Metadata.PoemTitle == nil || *n.Metadata.PoemTitle != "Ghazal of Dusk" {
					t.Fatalf("missing poem metadata on %s: %+v", n.Type, n.Metadata)
				}
			}
		}
		if aliceTypes[notifications.TypeUserFollowed] != 1 ||
			aliceTypes[notifications.TypePoemLiked] != 1 ||
			aliceTypes[notifications.TypePoemReposted] != 1 ||
			aliceTypes[notifications.TypeCommentCreated] != 2 ||
			aliceTypes[notifications.TypeCommentReplied] != 1 {
			t.Fatalf("unexpected alice notification type counts: %+v", aliceTypes)
		}

		bobUnread := fetchList(bob.Token, "?limit=20")
		bobTypes := make(map[string]int)
		for _, n := range bobUnread.Data {
			bobTypes[n.Type]++
		}
		if bobTypes[notifications.TypeCommentReplied] != 1 || bobTypes[notifications.TypeCommentLiked] != 1 {
			t.Fatalf("unexpected bob notification type counts: %+v", bobTypes)
		}

		// Best-effort guarantee: failing emitter never fails social mutation.
		resilientSocial := social.NewService(pool, queries, testS3PublicBaseURL, logger)
		resilientSocial.WithEmitter(failingEmitter{})
		if _, errResp := resilientSocial.FollowUser(ctx, dave.ID, alice.ID); errResp != nil {
			t.Fatalf("social write failed when emitter errored: %+v", errResp)
		}
	})

	t.Run("R2 & R3 pagination, validation, block filtering, mark read, and mark read-all", func(t *testing.T) {
		// Unauthenticated -> 401.
		if rr := doReq(http.MethodGet, "/api/v1/notifications", "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated status = %d, want 401", rr.Code)
		}
		// limit > 50 -> 422 VALIDATION_ERROR.
		if rr := doReq(http.MethodGet, "/api/v1/notifications?limit=51", alice.Token, nil); rr.Code != http.StatusUnprocessableEntity || decodeErrorCode(rr) != platform.CodeValidationError {
			t.Fatalf("limit=51 = (%d, %s), want 422 VALIDATION_ERROR", rr.Code, rr.Body.String())
		}
		// bad cursor -> 400 BAD_REQUEST.
		if rr := doReq(http.MethodGet, "/api/v1/notifications?cursor=not-base64!", alice.Token, nil); rr.Code != http.StatusBadRequest || decodeErrorCode(rr) != platform.CodeBadRequest {
			t.Fatalf("bad cursor = (%d, %s), want 400 BAD_REQUEST", rr.Code, rr.Body.String())
		}

		// Cursor pagination across Alice's notifications (limit=2).
		seenIDs := make(map[uuid.UUID]bool)
		var allItems []notifications.NotificationDTO
		cursor := ""
		for page := 0; page < 10; page++ {
			q := "?limit=2"
			if cursor != "" {
				q += "&cursor=" + cursor
			}
			resp := fetchList(alice.Token, q)
			for _, item := range resp.Data {
				if seenIDs[item.ID] {
					t.Fatalf("duplicate notification ID %s across pages", item.ID)
				}
				seenIDs[item.ID] = true
				allItems = append(allItems, item)
			}
			if !resp.Pagination.HasMore {
				break
			}
			cursor = resp.Pagination.NextCursor
		}
		if len(allItems) < 6 {
			t.Fatalf("expected at least 6 items across pages, got %d", len(allItems))
		}
		for i := 1; i < len(allItems); i++ {
			prev := allItems[i-1]
			curr := allItems[i]
			if prev.CreatedAt.Before(curr.CreatedAt) || (prev.CreatedAt.Equal(curr.CreatedAt) && prev.ID.String() <= curr.ID.String()) {
				t.Fatalf("out-of-order notifications at %d: prev=(%s,%s) curr=(%s,%s)", i, prev.CreatedAt, prev.ID, curr.CreatedAt, curr.ID)
			}
		}

		// Invalid notificationId -> 400 BAD_REQUEST.
		if rr := doReq(http.MethodPost, "/api/v1/notifications/not-a-uuid/read", alice.Token, nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("invalid notificationId = %d, want 400", rr.Code)
		}

		// Cross-user mark-read -> 404 NOT_FOUND.
		bobList := fetchList(bob.Token, "?limit=20")
		if len(bobList.Data) == 0 {
			t.Fatal("expected bob to have notifications")
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/notifications/%s/read", bobList.Data[0].ID), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("cross-user mark read = %d, want 404", rr.Code)
		}

		// Find an unread notification from Bob on Alice's list, then block Bob.
		var bobNotifID uuid.UUID
		for _, item := range allItems {
			if item.ReadAt == nil && item.Actor != nil && item.Actor.ID == bob.ID {
				bobNotifID = item.ID
				break
			}
		}
		if bobNotifID == uuid.Nil {
			t.Fatal("expected unread notification from Bob in Alice's list")
		}

		beforeBlock := fetchList(alice.Token, "?limit=50")
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/users/%s/block", bob.ID), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("block bob status = %d", rr.Code)
		}

		// Blocked actor excluded from data, unreadCount, and single mark-read (404).
		afterBlock := fetchList(alice.Token, "?limit=50")
		if afterBlock.UnreadCount >= beforeBlock.UnreadCount {
			t.Fatalf("expected unreadCount to drop after blocking bob: before=%d after=%d", beforeBlock.UnreadCount, afterBlock.UnreadCount)
		}
		for _, item := range afterBlock.Data {
			if item.Actor != nil && item.Actor.ID == bob.ID {
				t.Fatalf("blocked actor %s appeared in notifications list", bob.ID)
			}
		}
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/notifications/%s/read", bobNotifID), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("mark-read on blocked actor notification = %d, want 404", rr.Code)
		}

		// Unblock restores Bob's notifications; mark single notification read idempotently.
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/block", bob.ID), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("unblock bob status = %d", rr.Code)
		}
		rrRead1 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/notifications/%s/read", bobNotifID), alice.Token, nil)
		if rrRead1.Code != http.StatusOK {
			t.Fatalf("mark read status = %d, body=%s", rrRead1.Code, rrRead1.Body.String())
		}
		var readEnv1 struct {
			Data notifications.MarkNotificationReadDTO `json:"data"`
		}
		if err := json.Unmarshal(rrRead1.Body.Bytes(), &readEnv1); err != nil {
			t.Fatalf("unmarshal mark-read: %v", err)
		}
		if readEnv1.Data.Notification.ReadAt == nil || readEnv1.Data.UnreadCount != beforeBlock.UnreadCount-1 {
			t.Fatalf("unexpected mark-read DTO: %+v (beforeUnread=%d)", readEnv1.Data, beforeBlock.UnreadCount)
		}

		// Idempotent repeat mark-read keeps same readAt and unreadCount.
		rrRead2 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/notifications/%s/read", bobNotifID), alice.Token, nil)
		if rrRead2.Code != http.StatusOK {
			t.Fatalf("repeat mark read status = %d", rrRead2.Code)
		}
		var readEnv2 struct {
			Data notifications.MarkNotificationReadDTO `json:"data"`
		}
		_ = json.Unmarshal(rrRead2.Body.Bytes(), &readEnv2)
		if readEnv2.Data.Notification.ReadAt == nil || !readEnv2.Data.Notification.ReadAt.Equal(*readEnv1.Data.Notification.ReadAt) || readEnv2.Data.UnreadCount != readEnv1.Data.UnreadCount {
			t.Fatalf("non-idempotent mark-read: first=%+v second=%+v", readEnv1.Data, readEnv2.Data)
		}
	})

	t.Run("R4 notification preferences GET, PATCH validation, and emit gating", func(t *testing.T) {
		rrGet := doReq(http.MethodGet, "/api/v1/notifications/preferences", carol.Token, nil)
		if rrGet.Code != http.StatusOK {
			t.Fatalf("GET preferences = %d, body=%s", rrGet.Code, rrGet.Body.String())
		}
		var getEnv struct {
			Data notifications.NotificationPreferencesDTO `json:"data"`
		}
		if err := json.Unmarshal(rrGet.Body.Bytes(), &getEnv); err != nil {
			t.Fatalf("unmarshal preferences: %v", err)
		}
		p := getEnv.Data
		if !p.PoemLiked || !p.CommentCreated || !p.CommentReplied || !p.CommentLiked || !p.PoemReposted || !p.UserFollowed || !p.AIJobCompleted {
			t.Fatalf("expected all 7 preferences true by default, got %+v", p)
		}

		// Empty PATCH body -> 422 VALIDATION_ERROR.
		rrEmpty := doReq(http.MethodPatch, "/api/v1/notifications/preferences", carol.Token, map[string]any{})
		if rrEmpty.Code != http.StatusUnprocessableEntity || decodeErrorCode(rrEmpty) != platform.CodeValidationError {
			t.Fatalf("empty PATCH = (%d, %s), want 422 VALIDATION_ERROR", rrEmpty.Code, rrEmpty.Body.String())
		}

		// Disable poemLiked only.
		rrPatch := doReq(http.MethodPatch, "/api/v1/notifications/preferences", carol.Token, map[string]any{
			"poemLiked": false,
		})
		if rrPatch.Code != http.StatusOK {
			t.Fatalf("PATCH preferences = %d, body=%s", rrPatch.Code, rrPatch.Body.String())
		}
		var patchEnv struct {
			Data notifications.NotificationPreferencesDTO `json:"data"`
		}
		_ = json.Unmarshal(rrPatch.Body.Bytes(), &patchEnv)
		if patchEnv.Data.PoemLiked || !patchEnv.Data.CommentCreated || !patchEnv.Data.AIJobCompleted {
			t.Fatalf("unexpected patched preferences: %+v", patchEnv.Data)
		}

		carolPoem := createPoem(carol.Token, "Morning Verse")
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/like", carolPoem.ID), dave.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("like carol poem = %d", rr.Code)
		}
		carolList := fetchList(carol.Token, "?limit=20")
		if len(carolList.Data) != 0 {
			t.Fatalf("expected disabled poemLiked notification to be suppressed, got %+v", carolList.Data)
		}
	})

	t.Run("R5 & R6 live SSE ticket + social event + DeleteMe stream revocation", func(t *testing.T) {
		victim := createUser("victim_sse")
		victimPoem := createPoem(victim.Token, "Streamed Couplet")

		rrTicket := doReq(http.MethodPost, "/api/v1/events/ticket", victim.Token, nil)
		if rrTicket.Code != http.StatusCreated {
			t.Fatalf("POST /events/ticket status = %d, body=%s", rrTicket.Code, rrTicket.Body.String())
		}
		var ticketEnv struct {
			Data notifications.SSETicketDTO `json:"data"`
		}
		if err := json.Unmarshal(rrTicket.Body.Bytes(), &ticketEnv); err != nil {
			t.Fatalf("unmarshal ticket: %v", err)
		}
		if ticketEnv.Data.Ticket == "" || ticketEnv.Data.ExpiresIn != 30 {
			t.Fatalf("unexpected ticket DTO: %+v", ticketEnv.Data)
		}

		streamCtx, streamCancel := context.WithTimeout(ctx, 5*time.Second)
		defer streamCancel()

		req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, srv.URL+"/api/v1/events/stream?ticket="+ticketEnv.Data.Ticket, nil)
		if err != nil {
			t.Fatalf("NewRequestWithContext: %v", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /events/stream: %v", err)
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stream status = %d, want 200", resp.StatusCode)
		}

		linesCh := make(chan string, 32)
		errCh := make(chan error, 1)
		go func() {
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				linesCh <- scanner.Text()
			}
			errCh <- scanner.Err()
		}()

		waitForPrefix := func(prefix string) string {
			t.Helper()
			deadline := time.After(3 * time.Second)
			for {
				select {
				case line := <-linesCh:
					if strings.HasPrefix(line, prefix) {
						return line
					}
				case err := <-errCh:
					t.Fatalf("stream closed waiting for %q: %v", prefix, err)
				case <-deadline:
					t.Fatalf("timed out waiting for SSE prefix %q", prefix)
				}
			}
		}

		waitForPrefix(": connected")

		// Live social repost pushes SSE notification frame.
		if rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/repost", victimPoem.ID), dave.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("repost status = %d", rr.Code)
		}
		waitForPrefix("event: notification")
		dataLine := waitForPrefix("data: ")
		var pushed notifications.NotificationDTO
		if err := json.Unmarshal([]byte(strings.TrimPrefix(dataLine, "data: ")), &pushed); err != nil {
			t.Fatalf("unmarshal pushed notification: %v (line=%s)", err, dataLine)
		}
		if pushed.Type != notifications.TypePoemReposted || pushed.TargetID != victimPoem.ID {
			t.Fatalf("unexpected pushed notification: %+v", pushed)
		}

		// Account deletion via DeleteMe immediately revokes the active SSE stream.
		rrDel := doReq(http.MethodDelete, "/api/v1/users/me", victim.Token, map[string]any{
			"password": testPassword,
		})
		if rrDel.Code != http.StatusNoContent {
			t.Fatalf("DELETE /users/me status = %d, body=%s", rrDel.Code, rrDel.Body.String())
		}

		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("expected clean EOF on DeleteMe stream revocation, got %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SSE stream to close on DeleteMe")
		}
	})

	t.Run("R7 90-day retention cleanup removes old rows and preserves recent rows", func(t *testing.T) {
		oldUser := createUser("retention_user")
		recentID := uuid.Must(uuid.NewV7())
		oldID := uuid.Must(uuid.NewV7())
		targetID := uuid.Must(uuid.NewV7())

		_, err := pool.Exec(ctx, `
			INSERT INTO notifications (id, recipient_id, actor_id, type, target_type, target_id, metadata, created_at)
			VALUES
				($1, $2, NULL, 'ai_job_completed', 'ai_job', $3, '{}'::jsonb, NOW() - INTERVAL '91 days'),
				($4, $2, NULL, 'ai_job_completed', 'ai_job', $3, '{}'::jsonb, NOW() - INTERVAL '10 days')
		`, oldID, oldUser.ID, targetID, recentID)
		if err != nil {
			t.Fatalf("seed retention notifications: %v", err)
		}

		deleted, err := notifications.NewRetentionCleaner(queries)(ctx)
		if err != nil {
			t.Fatalf("NewRetentionCleaner: %v", err)
		}
		if deleted != 1 {
			t.Fatalf("deleted = %d, want 1", deleted)
		}

		var remaining int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE recipient_id = $1`, oldUser.ID).Scan(&remaining); err != nil {
			t.Fatalf("count remaining: %v", err)
		}
		if remaining != 1 {
			t.Fatalf("remaining = %d, want 1", remaining)
		}
	})
}
