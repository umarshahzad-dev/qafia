package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/admin"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-admin-test"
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

type apiErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

func TestAdminModerationAndAuditLogsIntegration(t *testing.T) {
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

	var revokerMu sync.Mutex
	var revokedSSEUsers []uuid.UUID

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)
	usersSvc := users.NewService(pool, queries, nil, noopEnqueuer{}, testS3PublicBaseURL, logger)
	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	socialSvc := social.NewService(pool, queries, testS3PublicBaseURL, logger)
	adminSvc := admin.NewService(pool, queries, logger)
	adminSvc.WithSSERevoker(func(_ context.Context, userID uuid.UUID) error {
		revokerMu.Lock()
		revokedSSEUsers = append(revokedSSEUsers, userID)
		revokerMu.Unlock()
		return nil
	})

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
			admin.RegisterRoutes(v1, adminSvc, authSvc, rateLimiter)
		},
	})

	doReq := func(method, path, token string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = "203.0.113.88:12345"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	registerVerified := func(email, username, displayName string) (uuid.UUID, string, *http.Cookie) {
		rr := doReq(http.MethodPost, "/api/v1/auth/register", "", map[string]any{
			"email":             email,
			"username":          username,
			"displayName":       displayName,
			"password":          "correct-horse-battery-staple",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("register %s failed (%d): %s", username, rr.Code, rr.Body.String())
		}
		var resp struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode register resp: %v", err)
		}
		if _, err := pool.Exec(ctx, "UPDATE users SET email_verified = TRUE WHERE id = $1", resp.Data.User.ID); err != nil {
			t.Fatalf("verify user %s: %v", username, err)
		}
		var refreshCookie *http.Cookie
		for _, c := range rr.Result().Cookies() {
			if c.Name == "qafia_refresh" {
				refreshCookie = c
				break
			}
		}
		if refreshCookie == nil {
			t.Fatalf("expected qafia_refresh cookie for %s", username)
		}
		return resp.Data.User.ID, resp.Data.AccessToken, refreshCookie
	}

	assertErrCode := func(rr *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if rr.Code != wantStatus {
			t.Fatalf("status = %d, want %d; body=%s", rr.Code, wantStatus, rr.Body.String())
		}
		var eb apiErrorBody
		if err := json.Unmarshal(rr.Body.Bytes(), &eb); err != nil {
			t.Fatalf("decode error envelope: %v", err)
		}
		if eb.Error.Code != wantCode {
			t.Fatalf("error.code = %q, want %q; body=%s", eb.Error.Code, wantCode, rr.Body.String())
		}
	}

	adminID, adminToken, _ := registerVerified("admin@example.com", "mod_admin", "Mod Admin")
	secondAdminID, _, _ := registerVerified("admin2@example.com", "mod_admin_two", "Second Admin")
	suspendedAdminID, suspendedAdminToken, _ := registerVerified("suspadmin@example.com", "susp_admin", "Suspended Admin")
	if _, err := pool.Exec(ctx, "UPDATE users SET role = 'admin' WHERE id = ANY($1::uuid[])", []uuid.UUID{adminID, secondAdminID, suspendedAdminID}); err != nil {
		t.Fatalf("promote admins: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET status = 'suspended' WHERE id = $1", suspendedAdminID); err != nil {
		t.Fatalf("suspend admin3: %v", err)
	}

	poetID, poetToken, poetRefresh := registerVerified("poet@example.com", "rabi_poet", "Rabi Poet")
	reporterID, reporterToken, _ := registerVerified("reporter@example.com", "reader_rep", "Reader Reporter")
	suspUserID, suspUserToken, _ := registerVerified("suspuser@example.com", "susp_user", "Suspended User")
	if _, err := pool.Exec(ctx, "UPDATE users SET status = 'suspended' WHERE id = $1", suspUserID); err != nil {
		t.Fatalf("suspend user: %v", err)
	}

	// Create published poem, draft poem, and comment as fixtures.
	createPoem := func(token, title, content string, publish bool) uuid.UUID {
		rr := doReq(http.MethodPost, "/api/v1/poems", token, map[string]any{
			"title":    title,
			"content":  content,
			"language": "en",
			"publish":  publish,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("create poem failed (%d): %s", rr.Code, rr.Body.String())
		}
		var out struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode poem: %v", err)
		}
		return out.Data.ID
	}

	pubPoemID := createPoem(poetToken, "Lanterns by the River", "Soft evening light falls across the quiet courtyard stones and water.", true)
	draftPoemID := createPoem(poetToken, "Unfinished Draft", "Draft lines waiting for revision before midnight rain arrives.", false)
	deletePoemID := createPoem(poetToken, "Ephemeral Verse", "A poem that will be deleted before the report queue is inspected.", true)

	// Create a comment on pubPoemID.
	rr := doReq(http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/comments", pubPoemID), reporterToken, map[string]any{
		"content": "Quiet imagery throughout.",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create comment failed (%d): %s", rr.Code, rr.Body.String())
	}
	var commentResp struct {
		Data social.CommentDTO `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &commentResp); err != nil {
		t.Fatalf("decode comment: %v", err)
	}
	commentID := commentResp.Data.ID

	// Create 4 open reports (poem, comment, user, deleted-poem) spaced deterministically.
	createReport := func(targetType string, targetID uuid.UUID, reason, details string) uuid.UUID {
		r := doReq(http.MethodPost, "/api/v1/reports", reporterToken, map[string]any{
			"targetType": targetType,
			"targetId":   targetID.String(),
			"reason":     reason,
			"details":    details,
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("create report failed (%d): %s", r.Code, r.Body.String())
		}
		var out struct {
			Data social.ReportDTO `json:"data"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode report: %v", err)
		}
		return out.Data.ID
	}

	poemReportID := createReport("poem", pubPoemID, "spam", "Repeated spam link")
	time.Sleep(5 * time.Millisecond)
	commentReportID := createReport("comment", commentID, "harassment", "Targeted insult")
	time.Sleep(5 * time.Millisecond)
	userReportID := createReport("user", poetID, "impersonation", "Impersonating another poet")
	time.Sleep(5 * time.Millisecond)
	deletedTargetReportID := createReport("poem", deletePoemID, "other", "Will be deleted")

	// Hard-delete deletePoemID so its report tests exists=false preview.
	if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/poems/%s", deletePoemID), poetToken, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("delete poem failed (%d): %s", rr.Code, rr.Body.String())
	}

	// R1: RBAC matrix across all 6 admin endpoints.
	t.Run("R1 RBAC and suspension gate across all 6 admin endpoints", func(_ *testing.T) {
		endpoints := []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodGet, "/api/v1/admin/reports", nil},
			{http.MethodPost, fmt.Sprintf("/api/v1/admin/reports/%s/resolve", poemReportID), map[string]any{"resolution": "resolved", "reason": "ok"}},
			{http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", pubPoemID), map[string]any{"isHidden": true, "reason": "ok"}},
			{http.MethodPost, fmt.Sprintf("/api/v1/admin/comments/%s/visibility", commentID), map[string]any{"isHidden": true, "reason": "ok"}},
			{http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", poetID), map[string]any{"status": "suspended", "reason": "ok"}},
			{http.MethodGet, "/api/v1/admin/audit-logs", nil},
		}
		for _, ep := range endpoints {
			assertErrCode(doReq(ep.method, ep.path, "", ep.body), http.StatusUnauthorized, platform.CodeUnauthenticated)
			assertErrCode(doReq(ep.method, ep.path, reporterToken, ep.body), http.StatusForbidden, platform.CodeForbidden)
			assertErrCode(doReq(ep.method, ep.path, suspUserToken, ep.body), http.StatusForbidden, platform.CodeAccountSuspended)
			assertErrCode(doReq(ep.method, ep.path, suspendedAdminToken, ep.body), http.StatusForbidden, platform.CodeAccountSuspended)
		}

		// Invalid path UUIDs -> 400 BAD_REQUEST; malformed cursor -> 400 BAD_REQUEST.
		assertErrCode(doReq(http.MethodPost, "/api/v1/admin/reports/not-a-uuid/resolve", adminToken, map[string]any{"resolution": "resolved", "reason": "ok"}), http.StatusBadRequest, platform.CodeBadRequest)
		assertErrCode(doReq(http.MethodPost, "/api/v1/admin/poems/not-a-uuid/visibility", adminToken, map[string]any{"isHidden": true, "reason": "ok"}), http.StatusBadRequest, platform.CodeBadRequest)
		assertErrCode(doReq(http.MethodPost, "/api/v1/admin/comments/not-a-uuid/visibility", adminToken, map[string]any{"isHidden": true, "reason": "ok"}), http.StatusBadRequest, platform.CodeBadRequest)
		assertErrCode(doReq(http.MethodPost, "/api/v1/admin/users/not-a-uuid/status", adminToken, map[string]any{"status": "suspended", "reason": "ok"}), http.StatusBadRequest, platform.CodeBadRequest)
		assertErrCode(doReq(http.MethodGet, "/api/v1/admin/reports?cursor=bad!", adminToken, nil), http.StatusBadRequest, platform.CodeBadRequest)
		assertErrCode(doReq(http.MethodGet, "/api/v1/admin/audit-logs?cursor=bad!", adminToken, nil), http.StatusBadRequest, platform.CodeBadRequest)
	})

	// R2: Paginated open report queue (FIFO) + target enrichment.
	t.Run("R2 open report queue FIFO pagination and target enrichment", func(t *testing.T) {
		p1 := doReq(http.MethodGet, "/api/v1/admin/reports?status=open&limit=2", adminToken, nil)
		if p1.Code != http.StatusOK {
			t.Fatalf("page 1 status=%d body=%s", p1.Code, p1.Body.String())
		}
		var list1 struct {
			Data       []admin.ModerationReportDTO `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		if err := json.Unmarshal(p1.Body.Bytes(), &list1); err != nil {
			t.Fatalf("decode page 1: %v", err)
		}
		if len(list1.Data) != 2 || !list1.Pagination.HasMore || list1.Pagination.NextCursor == "" {
			t.Fatalf("unexpected page 1: len=%d pagination=%+v", len(list1.Data), list1.Pagination)
		}
		if list1.Data[0].ID != poemReportID || list1.Data[1].ID != commentReportID {
			t.Fatalf("expected FIFO order [poemReport, commentReport], got [%s, %s]", list1.Data[0].ID, list1.Data[1].ID)
		}
		if !list1.Data[0].Target.Exists || list1.Data[0].Target.Poem == nil || list1.Data[0].Target.Poem.Author == nil {
			t.Fatalf("expected enriched poem target on first report: %+v", list1.Data[0].Target)
		}
		if !list1.Data[1].Target.Exists || list1.Data[1].Target.Comment == nil {
			t.Fatalf("expected enriched comment target on second report: %+v", list1.Data[1].Target)
		}
		if list1.Data[0].Reporter == nil || list1.Data[0].Reporter.ID != reporterID {
			t.Fatalf("expected reporter ref, got %+v", list1.Data[0].Reporter)
		}

		p2 := doReq(http.MethodGet, "/api/v1/admin/reports?status=open&limit=2&cursor="+list1.Pagination.NextCursor, adminToken, nil)
		if p2.Code != http.StatusOK {
			t.Fatalf("page 2 status=%d body=%s", p2.Code, p2.Body.String())
		}
		var list2 struct {
			Data       []admin.ModerationReportDTO `json:"data"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		if err := json.Unmarshal(p2.Body.Bytes(), &list2); err != nil {
			t.Fatalf("decode page 2: %v", err)
		}
		if len(list2.Data) != 2 || list2.Pagination.HasMore {
			t.Fatalf("unexpected page 2: len=%d pagination=%+v", len(list2.Data), list2.Pagination)
		}
		if list2.Data[0].ID != userReportID || list2.Data[1].ID != deletedTargetReportID {
			t.Fatalf("expected FIFO order [userReport, deletedTargetReport], got [%s, %s]", list2.Data[0].ID, list2.Data[1].ID)
		}
		if !list2.Data[0].Target.Exists || list2.Data[0].Target.User == nil || list2.Data[0].Target.User.PoemsCount != 1 {
			t.Fatalf("expected enriched user target with poemsCount=1, got %+v", list2.Data[0].Target)
		}
		if list2.Data[1].Target.Exists || list2.Data[1].Target.Poem != nil {
			t.Fatalf("expected exists=false for deleted poem target, got %+v", list2.Data[1].Target)
		}
	})

	// R3: Resolve & Dismiss report + conflict + closed newest-first pagination.
	t.Run("R3 resolve and dismiss reports with 409 conflict and closed queue ordering", func(t *testing.T) {
		missingID, _ := uuid.NewV7()
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/reports/%s/resolve", missingID), adminToken, map[string]any{
			"resolution": "resolved",
			"reason":     "Not found check",
		}), http.StatusNotFound, platform.CodeNotFound)

		r1 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/reports/%s/resolve", userReportID), adminToken, map[string]any{
			"resolution": "resolved",
			"reason":     "Confirmed impersonation warning issued",
		})
		if r1.Code != http.StatusOK {
			t.Fatalf("resolve failed (%d): %s", r1.Code, r1.Body.String())
		}
		var out1 struct {
			Data admin.ModerationReportDTO `json:"data"`
		}
		if err := json.Unmarshal(r1.Body.Bytes(), &out1); err != nil {
			t.Fatalf("decode resolve: %v", err)
		}
		if out1.Data.Status != admin.ReportStatusResolved || out1.Data.ResolvedAt == nil || out1.Data.ResolvedBy == nil || out1.Data.ResolvedBy.ID != adminID {
			t.Fatalf("unexpected resolved report DTO: %+v", out1.Data)
		}

		// Re-resolving closed report -> 409 CONFLICT.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/reports/%s/resolve", userReportID), adminToken, map[string]any{
			"resolution": "dismissed",
			"reason":     "Duplicate close attempt",
		}), http.StatusConflict, "CONFLICT")

		time.Sleep(5 * time.Millisecond)
		r2 := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/reports/%s/resolve", deletedTargetReportID), adminToken, map[string]any{
			"resolution": "dismissed",
			"reason":     "Target already deleted by author",
		})
		if r2.Code != http.StatusOK {
			t.Fatalf("dismiss failed (%d): %s", r2.Code, r2.Body.String())
		}

		// Closed queue newest-first.
		closedResp := doReq(http.MethodGet, "/api/v1/admin/reports?status=dismissed&limit=10", adminToken, nil)
		if closedResp.Code != http.StatusOK {
			t.Fatalf("closed reports failed (%d): %s", closedResp.Code, closedResp.Body.String())
		}
		var closedList struct {
			Data []admin.ModerationReportDTO `json:"data"`
		}
		if err := json.Unmarshal(closedResp.Body.Bytes(), &closedList); err != nil {
			t.Fatalf("decode closed reports: %v", err)
		}
		if len(closedList.Data) != 1 || closedList.Data[0].ID != deletedTargetReportID {
			t.Fatalf("unexpected dismissed list: %+v", closedList.Data)
		}
	})

	// R4: Poem visibility + atomic poems_count + draft invariance + public read exclusion.
	t.Run("R4 poem visibility updates poems_count atomically for published only", func(t *testing.T) {
		missingID, _ := uuid.NewV7()
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", missingID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Missing poem",
		}), http.StatusNotFound, platform.CodeNotFound)

		// Unknown reportId -> 404 NOT_FOUND.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", pubPoemID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Bad report link",
			"reportId": missingID.String(),
		}), http.StatusNotFound, platform.CodeNotFound)

		// Hide published poem with reportId.
		hideResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", pubPoemID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Contains spam link",
			"reportId": poemReportID.String(),
		})
		if hideResp.Code != http.StatusOK {
			t.Fatalf("hide poem failed (%d): %s", hideResp.Code, hideResp.Body.String())
		}
		var visOut struct {
			Data admin.PoemVisibilityDTO `json:"data"`
		}
		if err := json.Unmarshal(hideResp.Body.Bytes(), &visOut); err != nil {
			t.Fatalf("decode hide poem: %v", err)
		}
		if !visOut.Data.IsHidden || visOut.Data.AuthorPoemsCount != 0 {
			t.Fatalf("expected isHidden=true authorPoemsCount=0, got %+v", visOut.Data)
		}

		// Public GET returns 404 while hidden.
		assertErrCode(doReq(http.MethodGet, fmt.Sprintf("/api/v1/poems/%s", pubPoemID), "", nil), http.StatusNotFound, platform.CodeNotFound)

		// Hidden poem still inspectable in report queue with exists=true, isHidden=true.
		qResp := doReq(http.MethodGet, "/api/v1/admin/reports?status=open&limit=10", adminToken, nil)
		var qList struct {
			Data []admin.ModerationReportDTO `json:"data"`
		}
		if err := json.Unmarshal(qResp.Body.Bytes(), &qList); err != nil {
			t.Fatalf("decode open queue: %v", err)
		}
		if len(qList.Data) == 0 || !qList.Data[0].Target.Exists || qList.Data[0].Target.Poem == nil || !qList.Data[0].Target.Poem.IsHidden {
			t.Fatalf("expected hidden poem preview in open report queue, got %+v", qList.Data)
		}

		// No-op hide -> 409 CONFLICT.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", pubPoemID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Duplicate hide",
		}), http.StatusConflict, "CONFLICT")

		// Unhide published poem -> count restores to 1 and public GET returns 200.
		unhideResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", pubPoemID), adminToken, map[string]any{
			"isHidden": false,
			"reason":   "False positive cleared",
		})
		if unhideResp.Code != http.StatusOK {
			t.Fatalf("unhide poem failed (%d): %s", unhideResp.Code, unhideResp.Body.String())
		}
		if err := json.Unmarshal(unhideResp.Body.Bytes(), &visOut); err != nil {
			t.Fatalf("decode unhide poem: %v", err)
		}
		if visOut.Data.IsHidden || visOut.Data.AuthorPoemsCount != 1 {
			t.Fatalf("expected isHidden=false authorPoemsCount=1, got %+v", visOut.Data)
		}
		if pubGet := doReq(http.MethodGet, fmt.Sprintf("/api/v1/poems/%s", pubPoemID), "", nil); pubGet.Code != http.StatusOK {
			t.Fatalf("expected public GET 200 after unhide, got %d: %s", pubGet.Code, pubGet.Body.String())
		}

		// Draft poem hide/unhide does not alter authorPoemsCount (stays 1).
		draftHide := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/poems/%s/visibility", draftPoemID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Hide draft",
		})
		if draftHide.Code != http.StatusOK {
			t.Fatalf("hide draft failed (%d): %s", draftHide.Code, draftHide.Body.String())
		}
		if err := json.Unmarshal(draftHide.Body.Bytes(), &visOut); err != nil {
			t.Fatalf("decode draft hide: %v", err)
		}
		if !visOut.Data.IsHidden || visOut.Data.AuthorPoemsCount != 1 {
			t.Fatalf("draft hide changed poems_count: %+v", visOut.Data)
		}
	})

	// R5: Comment visibility leaves comments_count unchanged and filters public comment reads.
	t.Run("R5 comment visibility filters public reads and preserves comments_count", func(t *testing.T) {
		hideResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/comments/%s/visibility", commentID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Harassment removed",
			"reportId": commentReportID.String(),
		})
		if hideResp.Code != http.StatusOK {
			t.Fatalf("hide comment failed (%d): %s", hideResp.Code, hideResp.Body.String())
		}
		var cOut struct {
			Data admin.CommentVisibilityDTO `json:"data"`
		}
		if err := json.Unmarshal(hideResp.Body.Bytes(), &cOut); err != nil {
			t.Fatalf("decode hide comment: %v", err)
		}
		if !cOut.Data.IsHidden || cOut.Data.AuthorID == nil || *cOut.Data.AuthorID != reporterID {
			t.Fatalf("unexpected comment visibility DTO: %+v", cOut.Data)
		}

		// Public GET /poems/{id}/comments excludes hidden comment, while poem comments_count remains 1.
		listResp := doReq(http.MethodGet, fmt.Sprintf("/api/v1/poems/%s/comments", pubPoemID), "", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf("list comments failed (%d): %s", listResp.Code, listResp.Body.String())
		}
		var cl struct {
			Data []social.CommentDTO `json:"data"`
		}
		if err := json.Unmarshal(listResp.Body.Bytes(), &cl); err != nil {
			t.Fatalf("decode comment list: %v", err)
		}
		if len(cl.Data) != 0 {
			t.Fatalf("expected 0 visible comments while hidden, got %d", len(cl.Data))
		}
		var commentsCount int32
		if err := pool.QueryRow(ctx, "SELECT comments_count FROM poems WHERE id = $1", pubPoemID).Scan(&commentsCount); err != nil {
			t.Fatalf("query comments_count: %v", err)
		}
		if commentsCount != 1 {
			t.Fatalf("comments_count = %d, want 1", commentsCount)
		}

		// No-op hide -> 409 CONFLICT.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/comments/%s/visibility", commentID), adminToken, map[string]any{
			"isHidden": true,
			"reason":   "Duplicate hide",
		}), http.StatusConflict, "CONFLICT")

		// Unhide comment -> visible again.
		unhideResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/comments/%s/visibility", commentID), adminToken, map[string]any{
			"isHidden": false,
			"reason":   "Restored on review",
		})
		if unhideResp.Code != http.StatusOK {
			t.Fatalf("unhide comment failed (%d): %s", unhideResp.Code, unhideResp.Body.String())
		}
		listResp2 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/poems/%s/comments", pubPoemID), "", nil)
		if err := json.Unmarshal(listResp2.Body.Bytes(), &cl); err != nil {
			t.Fatalf("decode comment list 2: %v", err)
		}
		if len(cl.Data) != 1 || cl.Data[0].ID != commentID {
			t.Fatalf("expected comment restored, got %+v", cl.Data)
		}
	})

	// R6: User status + admin protection + full revocation + unsuspend token_version check.
	t.Run("R6 user suspend/unsuspend revokes tokens, SSE, and bumps token_version", func(t *testing.T) {
		// Self-modification -> 403 FORBIDDEN.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", adminID), adminToken, map[string]any{
			"status": "suspended",
			"reason": "Self test",
		}), http.StatusForbidden, platform.CodeForbidden)

		// Modifying another admin -> 403 FORBIDDEN.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", secondAdminID), adminToken, map[string]any{
			"status": "suspended",
			"reason": "Admin target test",
		}), http.StatusForbidden, platform.CodeForbidden)

		// Suspend poet.
		suspResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", poetID), adminToken, map[string]any{
			"status":   "suspended",
			"reason":   "Repeated impersonation",
			"reportId": userReportID.String(),
		})
		if suspResp.Code != http.StatusOK {
			t.Fatalf("suspend user failed (%d): %s", suspResp.Code, suspResp.Body.String())
		}
		var uOut struct {
			Data admin.UserStatusDTO `json:"data"`
		}
		if err := json.Unmarshal(suspResp.Body.Bytes(), &uOut); err != nil {
			t.Fatalf("decode user status: %v", err)
		}
		if uOut.Data.Status != admin.UserStatusSuspended {
			t.Fatalf("expected suspended status, got %+v", uOut.Data)
		}

		// Verify SSE revoker callback fired for poetID.
		revokerMu.Lock()
		gotRevoked := append([]uuid.UUID(nil), revokedSSEUsers...)
		revokerMu.Unlock()
		if len(gotRevoked) != 1 || gotRevoked[0] != poetID {
			t.Fatalf("expected sseRevoker for %s, got %+v", poetID, gotRevoked)
		}

		// No-op suspend -> 409 CONFLICT.
		assertErrCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", poetID), adminToken, map[string]any{
			"status": "suspended",
			"reason": "Duplicate suspend",
		}), http.StatusConflict, "CONFLICT")

		// Pre-suspension JWT -> 403 ACCOUNT_SUSPENDED.
		assertErrCode(doReq(http.MethodGet, "/api/v1/auth/me", poetToken, nil), http.StatusForbidden, platform.CodeAccountSuspended)

		// Login -> 403 ACCOUNT_SUSPENDED.
		assertErrCode(doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]any{
			"email":    "poet@example.com",
			"password": "correct-horse-battery-staple",
		}), http.StatusForbidden, platform.CodeAccountSuspended)

		// Refresh with pre-suspension cookie -> rejected (401 TOKEN_REUSE_DETECTED because revoked_at != nil) & cookie cleared.
		refReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		refReq.RemoteAddr = "203.0.113.88:12345"
		refReq.Header.Set("Origin", testOrigin)
		refReq.Header.Set(auth.RequiredCSRFHeader, auth.RequiredCSRFValue)
		refReq.AddCookie(poetRefresh)
		refRR := httptest.NewRecorder()
		router.ServeHTTP(refRR, refReq)
		if refRR.Code != http.StatusUnauthorized && refRR.Code != http.StatusForbidden {
			t.Fatalf("expected 401/403 on suspended refresh, got %d: %s", refRR.Code, refRR.Body.String())
		}
		var clearedCookie bool
		for _, c := range refRR.Result().Cookies() {
			if c.Name == "qafia_refresh" && c.MaxAge < 0 {
				clearedCookie = true
			}
		}
		if !clearedCookie {
			t.Fatalf("expected qafia_refresh cookie to be cleared on revoked refresh")
		}

		// Unsuspend poet -> active again.
		unsuspResp := doReq(http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%s/status", poetID), adminToken, map[string]any{
			"status": "active",
			"reason": "Appeal accepted",
		})
		if unsuspResp.Code != http.StatusOK {
			t.Fatalf("unsuspend failed (%d): %s", unsuspResp.Code, unsuspResp.Body.String())
		}

		// Pre-suspension JWT MUST STILL be rejected (401 UNAUTHENTICATED) because token_version bumped.
		assertErrCode(doReq(http.MethodGet, "/api/v1/auth/me", poetToken, nil), http.StatusUnauthorized, platform.CodeUnauthenticated)

		// Fresh login now succeeds.
		loginResp := doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]any{
			"email":    "poet@example.com",
			"password": "correct-horse-battery-staple",
		})
		if loginResp.Code != http.StatusOK {
			t.Fatalf("expected login 200 after unsuspend, got %d: %s", loginResp.Code, loginResp.Body.String())
		}
	})

	// R7: Audit logs newest-first pagination + filters covering all 8 action types.
	t.Run("R7 audit logs newest-first pagination and filters cover all 8 actions", func(t *testing.T) {
		var all []admin.AuditLogDTO
		cursor := ""
		for {
			url := "/api/v1/admin/audit-logs?limit=3"
			if cursor != "" {
				url += "&cursor=" + cursor
			}
			rr := doReq(http.MethodGet, url, adminToken, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("list audit logs failed (%d): %s", rr.Code, rr.Body.String())
			}
			var page struct {
				Data       []admin.AuditLogDTO        `json:"data"`
				Pagination platform.PaginationDTO   `json:"pagination"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &page); err != nil {
				t.Fatalf("decode audit logs: %v", err)
			}
			all = append(all, page.Data...)
			if !page.Pagination.HasMore {
				break
			}
			cursor = page.Pagination.NextCursor
		}

		seenActions := make(map[string]bool)
		for i, item := range all {
			seenActions[item.Action] = true
			if item.Admin == nil || item.Admin.ID != adminID || item.Reason == "" {
				t.Fatalf("missing admin ref or reason in audit log: %+v", item)
			}
			if i > 0 && item.CreatedAt.After(all[i-1].CreatedAt) {
				t.Fatalf("audit logs not newest-first at index %d", i)
			}
		}

		expectedActions := []string{
			admin.ActionResolveReport, admin.ActionDismissReport,
			admin.ActionHidePoem, admin.ActionUnhidePoem,
			admin.ActionHideComment, admin.ActionUnhideComment,
			admin.ActionSuspendUser, admin.ActionUnsuspendUser,
		}
		for _, want := range expectedActions {
			if !seenActions[want] {
				t.Errorf("missing expected audit action %q in logs", want)
			}
		}

		// Filter by action & targetType.
		filtResp := doReq(http.MethodGet, "/api/v1/admin/audit-logs?action=hide_poem&targetType=poem&limit=10", adminToken, nil)
		if filtResp.Code != http.StatusOK {
			t.Fatalf("filtered audit logs failed (%d): %s", filtResp.Code, filtResp.Body.String())
		}
		var filt struct {
			Data []admin.AuditLogDTO `json:"data"`
		}
		if err := json.Unmarshal(filtResp.Body.Bytes(), &filt); err != nil {
			t.Fatalf("decode filtered audit logs: %v", err)
		}
		if len(filt.Data) != 2 {
			t.Fatalf("expected 2 hide_poem audit logs (pub + draft), got %d", len(filt.Data))
		}
		for _, item := range filt.Data {
			if item.Action != admin.ActionHidePoem || item.TargetType != "poem" {
				t.Fatalf("unexpected filtered item: %+v", item)
			}
		}
	})
}
