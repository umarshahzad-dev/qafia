package users_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-users-test"
	testS3PublicBaseURL = "http://localhost:9000/qafia-media"
	testOrigin          = "http://localhost:5173"
)

func validJPEGHeader() []byte {
	return []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
}

func validPNGHeader() []byte {
	return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R'}
}

func validWebPHeader() []byte {
	return []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}
}

func TestDetectVerifiedImageMIME(t *testing.T) {
	cases := []struct {
		name     string
		header   []byte
		wantMIME string
		wantOK   bool
	}{
		{name: "valid jpeg", header: validJPEGHeader(), wantMIME: "image/jpeg", wantOK: true},
		{name: "valid png", header: validPNGHeader(), wantMIME: "image/png", wantOK: true},
		{name: "valid webp", header: validWebPHeader(), wantMIME: "image/webp", wantOK: true},
		{name: "empty bytes", header: nil, wantOK: false},
		{name: "plain text", header: []byte("hello world"), wantOK: false},
		{name: "html", header: []byte("<html><body>xss</body></html>"), wantOK: false},
		{name: "svg", header: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), wantOK: false},
		{name: "gif89a", header: []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), wantOK: false},
		{name: "truncated webp", header: []byte("RIFF\x24\x00\x00\x00WEB"), wantOK: false},
		{name: "riff wav not webp", header: []byte("RIFF\x24\x00\x00\x00WAVEfmt "), wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMIME, gotOK := users.DetectVerifiedImageMIME(tc.header)
			if gotOK != tc.wantOK || gotMIME != tc.wantMIME {
				t.Fatalf("DetectVerifiedImageMIME = (%q, %v), want (%q, %v)", gotMIME, gotOK, tc.wantMIME, tc.wantOK)
			}
		})
	}
}

func TestValidationHelpers(t *testing.T) {
	t.Run("profile update boundaries and influences dedupe", func(t *testing.T) {
		okName := strings.Repeat("ش", 60)
		okBio := strings.Repeat("ب", 300)
		okLoc := strings.Repeat("ت", 100)
		okTheme := " dark "
		rawInf := []string{"  Mir Taqi  ", "mir taqi", "Rumi", "  Faiz  "}

		clean, fields := users.ValidateProfileUpdateInput(users.UpdateProfileInput{
			DisplayName: &okName,
			Bio:         &okBio,
			Location:    &okLoc,
			Theme:       &okTheme,
			Influences:  &rawInf,
		})
		if len(fields) > 0 {
			t.Fatalf("expected valid profile update, got fields=%+v", fields)
		}
		if *clean.Theme != "dark" {
			t.Fatalf("theme = %q, want dark", *clean.Theme)
		}
		wantInf := []string{"Mir Taqi", "Rumi", "Faiz"}
		if !slices.Equal(*clean.Influences, wantInf) {
			t.Fatalf("influences = %+v, want %+v", *clean.Influences, wantInf)
		}

		// Failures across boundary edges.
		emptyName := "   "
		longName := strings.Repeat("a", 61)
		longBio := strings.Repeat("a", 301)
		longLoc := strings.Repeat("a", 101)
		badTheme := "sepia"
		tooManyInf := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}
		longInf := []string{strings.Repeat("x", 51)}
		emptyInf := []string{"   "}

		for _, tc := range []struct {
			name      string
			in        users.UpdateProfileInput
			wantField string
		}{
			{"empty displayName", users.UpdateProfileInput{DisplayName: &emptyName}, "displayName"},
			{"61-rune displayName", users.UpdateProfileInput{DisplayName: &longName}, "displayName"},
			{"301-rune bio", users.UpdateProfileInput{Bio: &longBio}, "bio"},
			{"101-rune location", users.UpdateProfileInput{Location: &longLoc}, "location"},
			{"invalid theme", users.UpdateProfileInput{Theme: &badTheme}, "theme"},
			{"11 influences", users.UpdateProfileInput{Influences: &tooManyInf}, "influences"},
			{"51-rune influence", users.UpdateProfileInput{Influences: &longInf}, "influences"},
			{"blank influence", users.UpdateProfileInput{Influences: &emptyInf}, "influences"},
		} {
			_, got := users.ValidateProfileUpdateInput(tc.in)
			if len(got[tc.wantField]) == 0 {
				t.Errorf("%s: expected error on %q, got %+v", tc.name, tc.wantField, got)
			}
		}
	})

	t.Run("username regex", func(t *testing.T) {
		clean, fields := users.ValidateUsernameInput("  Mir_Taqi_99 ")
		if len(fields) > 0 || clean != "mir_taqi_99" {
			t.Fatalf("got (%q, %+v), want (mir_taqi_99, nil)", clean, fields)
		}
		for _, bad := range []string{"ab", strings.Repeat("a", 31), "bad-handle", "user name", "üser"} {
			if _, got := users.ValidateUsernameInput(bad); len(got["username"]) == 0 {
				t.Errorf("expected invalid username for %q", bad)
			}
		}
	})

	t.Run("presign bounds", func(t *testing.T) {
		_, ext, fields := users.ValidatePresignInput(users.PresignMediaInput{
			Purpose:     "avatar",
			ContentType: "image/jpeg",
			SizeBytes:   2 << 20,
		})
		if len(fields) > 0 || ext != "jpg" {
			t.Fatalf("expected valid 2MiB avatar, got ext=%q fields=%+v", ext, fields)
		}
		_, ext, fields = users.ValidatePresignInput(users.PresignMediaInput{
			Purpose:     "cover",
			ContentType: "image/webp",
			SizeBytes:   5 << 20,
		})
		if len(fields) > 0 || ext != "webp" {
			t.Fatalf("expected valid 5MiB cover, got ext=%q fields=%+v", ext, fields)
		}

		for _, tc := range []struct {
			name      string
			in        users.PresignMediaInput
			wantField string
		}{
			{"bad purpose", users.PresignMediaInput{Purpose: "poem", ContentType: "image/png", SizeBytes: 100}, "purpose"},
			{"bad contentType", users.PresignMediaInput{Purpose: "avatar", ContentType: "image/svg+xml", SizeBytes: 100}, "contentType"},
			{"zero bytes", users.PresignMediaInput{Purpose: "avatar", ContentType: "image/png", SizeBytes: 0}, "sizeBytes"},
			{"avatar over 2MiB", users.PresignMediaInput{Purpose: "avatar", ContentType: "image/png", SizeBytes: (2 << 20) + 1}, "sizeBytes"},
			{"cover over 5MiB", users.PresignMediaInput{Purpose: "cover", ContentType: "image/png", SizeBytes: (5 << 20) + 1}, "sizeBytes"},
		} {
			_, _, got := users.ValidatePresignInput(tc.in)
			if len(got[tc.wantField]) == 0 {
				t.Errorf("%s: expected error on %q, got %+v", tc.name, tc.wantField, got)
			}
		}
	})
}

type fakeS3Client struct {
	mu           sync.Mutex
	objects      map[string][]byte
	deletedKeys  []string
	failDelete   map[string]error
	presignCalls int
}

func newFakeS3Client() *fakeS3Client {
	return &fakeS3Client{
		objects:    make(map[string][]byte),
		failDelete: make(map[string]error),
	}
}

func (f *fakeS3Client) putObject(key string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = slices.Clone(data)
}

func (f *fakeS3Client) hasObject(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.objects[key]
	return ok
}

func (f *fakeS3Client) PresignPutObject(_ context.Context, key, _ string, _ int64, _ time.Duration) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.presignCalls++
	return "http://localhost:9000/qafia-media/" + key + "?X-Amz-Signature=test", nil
}

func (f *fakeS3Client) GetObjectRange(_ context.Context, key string, start, end int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return nil, &s3types.NoSuchKey{}
	}
	if start < 0 {
		start = 0
	}
	if int(start) >= len(data) {
		return []byte{}, nil
	}
	stop := int(end) + 1
	if stop > len(data) || end < start {
		stop = len(data)
	}
	return slices.Clone(data[start:stop]), nil
}

func (f *fakeS3Client) DeleteObject(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.failDelete[key]; ok {
		return err
	}
	f.deletedKeys = append(f.deletedKeys, key)
	if _, exists := f.objects[key]; !exists {
		return &s3types.NoSuchKey{}
	}
	delete(f.objects, key)
	return nil
}

type fakeEnqueuer struct {
	mu          sync.Mutex
	deletedKeys []string
}

func (f *fakeEnqueuer) EnqueueVerificationEmail(_ context.Context, _ uuid.UUID, _, _ string) error {
	return nil
}

func (f *fakeEnqueuer) EnqueuePasswordResetEmail(_ context.Context, _ uuid.UUID, _, _ string) error {
	return nil
}

func (f *fakeEnqueuer) EnqueueMediaDeleteKeys(_ context.Context, keys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedKeys = append(f.deletedKeys, keys...)
	return nil
}

func (f *fakeEnqueuer) EnqueueAIAnalysis(_ context.Context, _ uuid.UUID) error {
	return nil
}

func (f *fakeEnqueuer) EnqueueAIGenerate(_ context.Context, _ uuid.UUID) error {
	return nil
}

func (f *fakeEnqueuer) snapshotDeletedKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.deletedKeys)
}

func TestUsersAndMediaIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	s3Fake := newFakeS3Client()
	enqueuerFake := &fakeEnqueuer{}
	rateLimiter := platform.NewRateLimiter(redisClient, logger)

	currentNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
	}

	authSvc := auth.NewService(pool, queries, testJWTSecret, enqueuerFake, logger)
	authSvc.WithClock(nowFn)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)

	usersSvc := users.NewService(pool, queries, s3Fake, enqueuerFake, testS3PublicBaseURL, logger)
	usersSvc.WithClock(nowFn)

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
		},
	})

	doReq := func(method, path, remoteAddr string, body any, bearer string) *httptest.ResponseRecorder {
		var bodyReader *bytes.Reader
		if body != nil {
			raw, mErr := json.Marshal(body)
			if mErr != nil {
				t.Fatalf("marshal request body: %v", mErr)
			}
			bodyReader = bytes.NewReader(raw)
		} else {
			bodyReader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, bodyReader)
		req.RemoteAddr = remoteAddr
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	registerUser := func(email, username, displayName, primaryLang string, selected []string, ip string) auth.SessionDTO {
		rec := doReq(http.MethodPost, "/api/v1/auth/register", ip, map[string]any{
			"email":             email,
			"username":          username,
			"displayName":       displayName,
			"password":          "my-secret-passphrase",
			"primaryLanguage":   primaryLang,
			"selectedLanguages": selected,
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("register %s failed (%d): %s", username, rec.Code, rec.Body.String())
		}
		var out struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal register %s: %v", username, err)
		}
		return out.Data
	}

	assertErrorCode := func(rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if rec.Code != wantStatus {
			t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
		}
		var errEnv platform.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errEnv); err != nil {
			t.Fatalf("unmarshal error body: %v (%s)", err, rec.Body.String())
		}
		if errEnv.ErrorBody.Code != wantCode {
			t.Fatalf("error code = %q, want %q; body=%s", errEnv.ErrorBody.Code, wantCode, rec.Body.String())
		}
	}

	mir := registerUser("mir@example.com", "mir_taqi", "Mir Taqi", "ur", []string{"ur", "en"}, "198.51.100.10:1234")
	ayse := registerUser("ayse@example.com", "ayse_k", "Ayse K", "tr", []string{"tr", "en"}, "198.51.100.11:1234")
	suspendedUser := registerUser("susp@example.com", "susp_poet", "Suspended Poet", "en", []string{"en"}, "198.51.100.12:1234")
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspendedUser.User.ID); err != nil {
		t.Fatalf("suspend user: %v", err)
	}

	t.Run("GET /users/{username} privacy, follows, suspended, and bidirectional blocks", func(t *testing.T) {
		// Guest lookup (mixed-case handle) succeeds and omits private fields.
		guestRec := doReq(http.MethodGet, "/api/v1/users/MIR_TAQI", "198.51.100.20:1001", nil, "")
		if guestRec.Code != http.StatusOK {
			t.Fatalf("guest profile status = %d, want 200; body=%s", guestRec.Code, guestRec.Body.String())
		}
		rawBody := guestRec.Body.String()
		for _, forbidden := range []string{`"email"`, `"passwordHash"`, `"role"`, `"theme"`, `"interfaceLanguage"`, `"emailVerified"`} {
			if strings.Contains(rawBody, forbidden) {
				t.Fatalf("public profile leaked private field %s: %s", forbidden, rawBody)
			}
		}
		var pubEnv struct {
			Data users.PublicProfileDTO `json:"data"`
		}
		if err := json.Unmarshal(guestRec.Body.Bytes(), &pubEnv); err != nil {
			t.Fatalf("unmarshal public profile: %v", err)
		}
		if pubEnv.Data.Username != "mir_taqi" || pubEnv.Data.IsFollowing {
			t.Fatalf("unexpected guest profile: %+v", pubEnv.Data)
		}

		// Insert follow ayse -> mir and verify isFollowing toggles true for ayse.
		if _, err := pool.Exec(ctx, `INSERT INTO follows (follower_id, following_id) VALUES ($1, $2)`, ayse.User.ID, mir.User.ID); err != nil {
			t.Fatalf("insert follow: %v", err)
		}
		authedRec := doReq(http.MethodGet, "/api/v1/users/mir_taqi", "198.51.100.21:1001", nil, ayse.AccessToken)
		if authedRec.Code != http.StatusOK {
			t.Fatalf("authed profile status = %d, want 200", authedRec.Code)
		}
		_ = json.Unmarshal(authedRec.Body.Bytes(), &pubEnv)
		if !pubEnv.Data.IsFollowing {
			t.Fatal("expected isFollowing=true when viewer follows target")
		}

		// Nonexistent and suspended -> 404 NOT_FOUND.
		assertErrorCode(doReq(http.MethodGet, "/api/v1/users/nobody_here", "198.51.100.22:1001", nil, ""), http.StatusNotFound, platform.CodeNotFound)
		assertErrorCode(doReq(http.MethodGet, "/api/v1/users/susp_poet", "198.51.100.22:1001", nil, ayse.AccessToken), http.StatusNotFound, platform.CodeNotFound)

		// Bidirectional block: ayse blocks mir -> neither can view the other.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, ayse.User.ID, mir.User.ID); err != nil {
			t.Fatalf("insert block: %v", err)
		}
		assertErrorCode(doReq(http.MethodGet, "/api/v1/users/mir_taqi", "198.51.100.23:1001", nil, ayse.AccessToken), http.StatusNotFound, platform.CodeNotFound)
		assertErrorCode(doReq(http.MethodGet, "/api/v1/users/ayse_k", "198.51.100.24:1001", nil, mir.AccessToken), http.StatusNotFound, platform.CodeNotFound)

		// Cleanup follow & block for later subtests.
		if _, err := pool.Exec(ctx, `DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2`, ayse.User.ID, mir.User.ID); err != nil {
			t.Fatalf("delete block: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM follows WHERE follower_id = $1 AND following_id = $2`, ayse.User.ID, mir.User.ID); err != nil {
			t.Fatalf("delete follow: %v", err)
		}
	})

	t.Run("PATCH /users/me partial updates and validation", func(t *testing.T) {
		assertErrorCode(doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.30:1001", map[string]any{"theme": "dark"}, ""), http.StatusUnauthorized, platform.CodeUnauthenticated)

		// Empty body -> 200 no-op.
		noopRec := doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.31:1001", map[string]any{}, mir.AccessToken)
		if noopRec.Code != http.StatusOK {
			t.Fatalf("noop PATCH /users/me status = %d, want 200; body=%s", noopRec.Code, noopRec.Body.String())
		}

		// Theme-only update.
		themeRec := doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.31:1001", map[string]any{"theme": "dark"}, mir.AccessToken)
		if themeRec.Code != http.StatusOK {
			t.Fatalf("theme PATCH /users/me status = %d, want 200; body=%s", themeRec.Code, themeRec.Body.String())
		}
		var meEnv struct {
			Data auth.PrivateUserDTO `json:"data"`
		}
		_ = json.Unmarshal(themeRec.Body.Bytes(), &meEnv)
		if meEnv.Data.Theme != "dark" || meEnv.Data.DisplayName != "Mir Taqi" {
			t.Fatalf("unexpected theme-only update result: %+v", meEnv.Data)
		}

		// Full profile update including influences dedupe + trimming.
		fullRec := doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.31:1001", map[string]any{
			"displayName": "  Mir Taqi Mir  ",
			"bio":         "  Delhi classical ghazal poet  ",
			"location":    "  Delhi  ",
			"influences":  []string{"  Saadi  ", "saadi", "Hafez"},
		}, mir.AccessToken)
		if fullRec.Code != http.StatusOK {
			t.Fatalf("full PATCH /users/me status = %d, want 200; body=%s", fullRec.Code, fullRec.Body.String())
		}
		_ = json.Unmarshal(fullRec.Body.Bytes(), &meEnv)
		if meEnv.Data.DisplayName != "Mir Taqi Mir" ||
			meEnv.Data.Bio != "Delhi classical ghazal poet" ||
			meEnv.Data.Location != "Delhi" ||
			meEnv.Data.Theme != "dark" ||
			meEnv.Data.Role != "user" ||
			!slices.Equal(meEnv.Data.Influences, []string{"Saadi", "Hafez"}) {
			t.Fatalf("unexpected full profile update: %+v", meEnv.Data)
		}

		// Privileged field like role cannot be mass-assigned -> 422 VALIDATION_ERROR.
		roleRec := doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.31:1001", map[string]any{
			"role": "admin",
		}, mir.AccessToken)
		assertErrorCode(roleRec, http.StatusUnprocessableEntity, platform.CodeValidationError)

		// Validation error -> 422 with fields map.
		badRec := doReq(http.MethodPatch, "/api/v1/users/me", "198.51.100.31:1001", map[string]any{
			"theme": "invalid",
			"bio":   strings.Repeat("a", 301),
		}, mir.AccessToken)
		assertErrorCode(badRec, http.StatusUnprocessableEntity, platform.CodeValidationError)
	})

	t.Run("PATCH /users/me/username updates, idempotent self, 409 collision, 422 invalid", func(t *testing.T) {
		assertErrorCode(doReq(http.MethodPatch, "/api/v1/users/me/username", "198.51.100.40:1001", map[string]any{"username": "ayse_k"}, mir.AccessToken), http.StatusConflict, platform.CodeUsernameTaken)
		assertErrorCode(doReq(http.MethodPatch, "/api/v1/users/me/username", "198.51.100.40:1001", map[string]any{"username": "bad-handle!"}, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)

		// Idempotent same username -> 200.
		sameRec := doReq(http.MethodPatch, "/api/v1/users/me/username", "198.51.100.40:1001", map[string]any{"username": "MIR_TAQI"}, mir.AccessToken)
		if sameRec.Code != http.StatusOK {
			t.Fatalf("idempotent username status = %d, want 200; body=%s", sameRec.Code, sameRec.Body.String())
		}

		// Rename to new handle -> 200.
		newRec := doReq(http.MethodPatch, "/api/v1/users/me/username", "198.51.100.40:1001", map[string]any{"username": "mir_taqi_mir"}, mir.AccessToken)
		if newRec.Code != http.StatusOK {
			t.Fatalf("rename username status = %d, want 200; body=%s", newRec.Code, newRec.Body.String())
		}
		var meEnv struct {
			Data auth.PrivateUserDTO `json:"data"`
		}
		_ = json.Unmarshal(newRec.Body.Bytes(), &meEnv)
		if meEnv.Data.Username != "mir_taqi_mir" {
			t.Fatalf("username = %q, want mir_taqi_mir", meEnv.Data.Username)
		}
	})

	t.Run("PUT /users/me/languages updates and preserves omitted interfaceLanguage", func(t *testing.T) {
		// Update all 3 fields (including dedupe preserving order).
		rec := doReq(http.MethodPut, "/api/v1/users/me/languages", "198.51.100.50:1001", map[string]any{
			"interfaceLanguage": "ur",
			"primaryLanguage":   "ar",
			"selectedLanguages": []string{"ar", "ur", "ar", "en"},
		}, mir.AccessToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT languages status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var meEnv struct {
			Data auth.PrivateUserDTO `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &meEnv)
		if meEnv.Data.InterfaceLanguage != "ur" ||
			meEnv.Data.PrimaryLanguage != "ar" ||
			!slices.Equal(meEnv.Data.SelectedLanguages, []string{"ar", "ur", "en"}) {
			t.Fatalf("unexpected language update: %+v", meEnv.Data)
		}

		// Omit interfaceLanguage -> retains "ur".
		rec2 := doReq(http.MethodPut, "/api/v1/users/me/languages", "198.51.100.50:1001", map[string]any{
			"primaryLanguage":   "ur",
			"selectedLanguages": []string{"ur", "en"},
		}, mir.AccessToken)
		if rec2.Code != http.StatusOK {
			t.Fatalf("PUT languages omit interfaceLanguage status = %d, want 200; body=%s", rec2.Code, rec2.Body.String())
		}
		_ = json.Unmarshal(rec2.Body.Bytes(), &meEnv)
		if meEnv.Data.InterfaceLanguage != "ur" || meEnv.Data.PrimaryLanguage != "ur" {
			t.Fatalf("expected interfaceLanguage=ur retained, got %+v", meEnv.Data)
		}

		// Reject inactive/unknown language, primary not in selected, >5 languages -> 422.
		if _, err := pool.Exec(ctx, `INSERT INTO languages (code, name, native_name, direction, is_active, sort_order) VALUES ('fa', 'Persian', 'فارسی', 'rtl', FALSE, 99) ON CONFLICT (code) DO NOTHING`); err != nil {
			t.Fatalf("insert inactive language: %v", err)
		}
		assertErrorCode(doReq(http.MethodPut, "/api/v1/users/me/languages", "198.51.100.50:1001", map[string]any{
			"primaryLanguage":   "fa",
			"selectedLanguages": []string{"fa", "en"},
		}, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)
		assertErrorCode(doReq(http.MethodPut, "/api/v1/users/me/languages", "198.51.100.50:1001", map[string]any{
			"primaryLanguage":   "tr",
			"selectedLanguages": []string{"ur", "en"},
		}, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)
		assertErrorCode(doReq(http.MethodPut, "/api/v1/users/me/languages", "198.51.100.50:1001", map[string]any{
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en", "ur", "tr", "bn", "ar", "fr"},
		}, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)
	})

	t.Run("POST /media/presign and /media/{mediaId}/confirm full lifecycle", func(t *testing.T) {
		presign := func(bearer, purpose, contentType string, size int64) users.PresignMediaDTO {
			rec := doReq(http.MethodPost, "/api/v1/media/presign", "198.51.100.60:1001", map[string]any{
				"purpose":     purpose,
				"contentType": contentType,
				"sizeBytes":   size,
			}, bearer)
			if rec.Code != http.StatusCreated {
				t.Fatalf("presign %s failed (%d): %s", purpose, rec.Code, rec.Body.String())
			}
			var out struct {
				Data users.PresignMediaDTO `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("unmarshal presign: %v", err)
			}
			if out.Data.Method != http.MethodPut || out.Data.ExpiresIn != 300 || out.Data.Headers["Content-Type"] != contentType {
				t.Fatalf("unexpected presign payload: %+v", out.Data)
			}
			return out.Data
		}

		// Invalid UUID on confirm -> 400 BAD_REQUEST.
		assertErrorCode(doReq(http.MethodPost, "/api/v1/media/not-a-uuid/confirm", "198.51.100.60:1001", nil, mir.AccessToken), http.StatusBadRequest, platform.CodeBadRequest)

		// 1. Happy path avatar (WebP) + cover (PNG).
		av1 := presign(mir.AccessToken, "avatar", "image/webp", 2048)
		av1Key := fmt.Sprintf("users/%s/avatar/%s.webp", mir.User.ID.String(), av1.MediaID.String())

		// Missing S3 object -> 422 VALIDATION_ERROR.
		assertErrorCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", av1.MediaID), "198.51.100.60:1001", nil, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)

		// IDOR: ayse tries to confirm mir's mediaId -> 404 NOT_FOUND.
		s3Fake.putObject(av1Key, validWebPHeader())
		assertErrorCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", av1.MediaID), "198.51.100.61:1001", nil, ayse.AccessToken), http.StatusNotFound, platform.CodeNotFound)

		// Confirm av1 -> 200 active.
		confirmRec := doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", av1.MediaID), "198.51.100.60:1001", nil, mir.AccessToken)
		if confirmRec.Code != http.StatusOK {
			t.Fatalf("confirm av1 status = %d, want 200; body=%s", confirmRec.Code, confirmRec.Body.String())
		}
		var confEnv struct {
			Data users.ConfirmedMediaDTO `json:"data"`
		}
		_ = json.Unmarshal(confirmRec.Body.Bytes(), &confEnv)
		wantAv1URL := testS3PublicBaseURL + "/" + av1Key
		if confEnv.Data.URL != wantAv1URL || confEnv.Data.Purpose != "avatar" || confEnv.Data.MimeType != "image/webp" {
			t.Fatalf("unexpected confirmed avatar: %+v", confEnv.Data)
		}

		// Idempotent re-confirm -> 200.
		reconfirmRec := doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", av1.MediaID), "198.51.100.60:1001", nil, mir.AccessToken)
		if reconfirmRec.Code != http.StatusOK {
			t.Fatalf("reconfirm av1 status = %d, want 200; body=%s", reconfirmRec.Code, reconfirmRec.Body.String())
		}

		// Confirm cover (PNG).
		cov1 := presign(mir.AccessToken, "cover", "image/png", 4096)
		cov1Key := fmt.Sprintf("users/%s/cover/%s.png", mir.User.ID.String(), cov1.MediaID.String())
		s3Fake.putObject(cov1Key, validPNGHeader())
		covConfirm := doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", cov1.MediaID), "198.51.100.60:1001", nil, mir.AccessToken)
		if covConfirm.Code != http.StatusOK {
			t.Fatalf("confirm cov1 status = %d, want 200; body=%s", covConfirm.Code, covConfirm.Body.String())
		}
		wantCov1URL := testS3PublicBaseURL + "/" + cov1Key

		// Verify avatarUrl & coverUrl appear on both GET /users/{username} and GET /auth/me (R7 parity).
		pubRec := doReq(http.MethodGet, "/api/v1/users/mir_taqi_mir", "198.51.100.60:1001", nil, "")
		if pubRec.Code != http.StatusOK {
			t.Fatalf("GET /users/mir_taqi_mir status = %d", pubRec.Code)
		}
		var pubOut struct {
			Data users.PublicProfileDTO `json:"data"`
		}
		_ = json.Unmarshal(pubRec.Body.Bytes(), &pubOut)
		if pubOut.Data.AvatarURL == nil || *pubOut.Data.AvatarURL != wantAv1URL || pubOut.Data.CoverURL == nil || *pubOut.Data.CoverURL != wantCov1URL {
			t.Fatalf("public profile media mismatch: avatar=%v cover=%v", pubOut.Data.AvatarURL, pubOut.Data.CoverURL)
		}

		meRec := doReq(http.MethodGet, "/api/v1/auth/me", "198.51.100.60:1001", nil, mir.AccessToken)
		if meRec.Code != http.StatusOK {
			t.Fatalf("GET /auth/me status = %d", meRec.Code)
		}
		var meOut struct {
			Data auth.PrivateUserDTO `json:"data"`
		}
		_ = json.Unmarshal(meRec.Body.Bytes(), &meOut)
		if meOut.Data.AvatarURL == nil || *meOut.Data.AvatarURL != wantAv1URL || meOut.Data.CoverURL == nil || *meOut.Data.CoverURL != wantCov1URL {
			t.Fatalf("/auth/me media mismatch: avatar=%v cover=%v", meOut.Data.AvatarURL, meOut.Data.CoverURL)
		}

		// 2. Spoofed bytes (PNG bytes uploaded for declared image/jpeg) -> 422, deletes S3 object, marks row deleted, leaves av1 untouched.
		spoof := presign(mir.AccessToken, "avatar", "image/jpeg", 1024)
		spoofKey := fmt.Sprintf("users/%s/avatar/%s.jpg", mir.User.ID.String(), spoof.MediaID.String())
		s3Fake.putObject(spoofKey, validPNGHeader())
		assertErrorCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", spoof.MediaID), "198.51.100.60:1001", nil, mir.AccessToken), http.StatusUnprocessableEntity, platform.CodeValidationError)
		if s3Fake.hasObject(spoofKey) {
			t.Fatalf("expected spoofed S3 key %q to be deleted immediately", spoofKey)
		}
		var spoofStatus string
		if err := pool.QueryRow(ctx, `SELECT status FROM media_assets WHERE id = $1`, spoof.MediaID).Scan(&spoofStatus); err != nil {
			t.Fatalf("query spoof status: %v", err)
		}
		if spoofStatus != "deleted" {
			t.Fatalf("spoof media status = %q, want deleted", spoofStatus)
		}
		// Re-confirming a deleted media asset returns 404 NOT_FOUND.
		assertErrorCode(doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", spoof.MediaID), "198.51.100.60:1001", nil, mir.AccessToken), http.StatusNotFound, platform.CodeNotFound)

		// 3. Replacement path: confirming a second avatar marks av1 deleted and enqueues media:delete_keys for av1Key.
		av2 := presign(mir.AccessToken, "avatar", "image/jpeg", 1500)
		av2Key := fmt.Sprintf("users/%s/avatar/%s.jpg", mir.User.ID.String(), av2.MediaID.String())
		s3Fake.putObject(av2Key, validJPEGHeader())
		av2Confirm := doReq(http.MethodPost, fmt.Sprintf("/api/v1/media/%s/confirm", av2.MediaID), "198.51.100.60:1001", nil, mir.AccessToken)
		if av2Confirm.Code != http.StatusOK {
			t.Fatalf("confirm av2 status = %d, want 200; body=%s", av2Confirm.Code, av2Confirm.Body.String())
		}
		var av1Status string
		if err := pool.QueryRow(ctx, `SELECT status FROM media_assets WHERE id = $1`, av1.MediaID).Scan(&av1Status); err != nil {
			t.Fatalf("query av1 status: %v", err)
		}
		if av1Status != "deleted" {
			t.Fatalf("replaced av1 status = %q, want deleted", av1Status)
		}
		if !slices.Contains(enqueuerFake.snapshotDeletedKeys(), av1Key) {
			t.Fatalf("expected %q in enqueued media:delete_keys, got %+v", av1Key, enqueuerFake.snapshotDeletedKeys())
		}
	})

	t.Run("CleanupOrphanMedia and worker mux media:cleanup_orphans", func(t *testing.T) {
		// Seed 4 media_assets states:
		// 1) old pending (>1h) with existing S3 object -> purged
		// 2) soft-deleted where S3 returns NoSuchKey -> purged
		// 3) soft-deleted where S3 fails transiently -> retained in DB until S3 succeeds
		// 4) fresh pending (<1h) -> untouched
		oldPendingID := uuid.Must(uuid.NewV7())
		deletedMissingS3ID := uuid.Must(uuid.NewV7())
		deletedFailS3ID := uuid.Must(uuid.NewV7())
		freshPendingID := uuid.Must(uuid.NewV7())

		oldPendingKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, oldPendingID)
		deletedMissingKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, deletedMissingS3ID)
		deletedFailKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, deletedFailS3ID)
		freshPendingKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, freshPendingID)

		s3Fake.putObject(oldPendingKey, validPNGHeader())
		s3Fake.putObject(freshPendingKey, validPNGHeader())
		s3Fake.putObject(deletedFailKey, validPNGHeader())
		s3Fake.failDelete[deletedFailKey] = errors.New("transient s3 error")

		now := nowFn()
		insertAsset := func(id uuid.UUID, key, status string, createdAt time.Time) {
			if _, err := pool.Exec(ctx,
				`INSERT INTO media_assets (id, owner_id, purpose, storage_key, mime_type, size_bytes, status, created_at)
				 VALUES ($1, $2, 'avatar', $3, 'image/png', 1024, $4, $5)`,
				id, ayse.User.ID, key, status, createdAt,
			); err != nil {
				t.Fatalf("insert media_asset %s: %v", id, err)
			}
		}

		insertAsset(oldPendingID, oldPendingKey, "pending", now.Add(-2*time.Hour))
		insertAsset(deletedMissingS3ID, deletedMissingKey, "deleted", now.Add(-5*time.Minute))
		insertAsset(deletedFailS3ID, deletedFailKey, "deleted", now.Add(-10*time.Minute))
		insertAsset(freshPendingID, freshPendingKey, "pending", now.Add(-30*time.Minute))

		mux := platform.NewWorkerMuxWithHandlers("http://localhost:5173", nil, s3Fake, platform.WorkerHandlers{
			OrphanMediaCleaner: usersSvc.CleanupOrphanMedia,
		}, logger)

		// Verify NewOrphanMediaCleaner constructor returns a valid cleaner too.
		if defaultCleaner := users.NewOrphanMediaCleaner(queries, s3Fake, logger); defaultCleaner == nil {
			t.Fatal("expected non-nil NewOrphanMediaCleaner")
		}

		// First run: cleans oldPending + deletedMissingS3, fails on deletedFailS3 and keeps it in DB.
		err := mux.ProcessTask(ctx, asynq.NewTask(platform.TaskTypeMediaCleanupOrphans, nil))
		if err == nil || !strings.Contains(err.Error(), "transient s3 error") {
			t.Fatalf("expected transient s3 error, got %v", err)
		}

		rowExists := func(id uuid.UUID) bool {
			var count int
			if qErr := pool.QueryRow(ctx, `SELECT COUNT(*) FROM media_assets WHERE id = $1`, id).Scan(&count); qErr != nil {
				t.Fatalf("count media_asset %s: %v", id, qErr)
			}
			return count > 0
		}

		if rowExists(oldPendingID) || s3Fake.hasObject(oldPendingKey) {
			t.Fatal("expected old pending asset and S3 object to be purged")
		}
		if rowExists(deletedMissingS3ID) {
			t.Fatal("expected deleted asset with missing S3 key to be purged")
		}
		if !rowExists(deletedFailS3ID) {
			t.Fatal("expected deleted asset with transient S3 delete error to be retained in DB")
		}
		if !rowExists(freshPendingID) || !s3Fake.hasObject(freshPendingKey) {
			t.Fatal("expected fresh (<1h) pending asset to remain untouched")
		}

		// Clear transient S3 error and rerun via mux -> cleans deletedFailS3ID cleanly.
		delete(s3Fake.failDelete, deletedFailKey)
		if err := mux.ProcessTask(ctx, asynq.NewTask(platform.TaskTypeMediaCleanupOrphans, nil)); err != nil {
			t.Fatalf("second orphan cleanup run failed: %v", err)
		}
		if rowExists(deletedFailS3ID) || s3Fake.hasObject(deletedFailKey) {
			t.Fatal("expected previously failing deleted asset to be purged after S3 recovery")
		}
		if !rowExists(freshPendingID) {
			t.Fatal("expected fresh pending asset to still remain untouched")
		}

		// F-07 regression: active confirmed assets (even created >1h ago) are never deleted by CleanupOrphanMedia
		// or DeleteMediaAssetsByIDs, and racing ConfirmMedia vs CleanupOrphanMedia never deletes an active asset.
		activeOldID := uuid.Must(uuid.NewV7())
		activeOldKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, activeOldID)
		s3Fake.putObject(activeOldKey, validPNGHeader())
		insertAsset(activeOldID, activeOldKey, "active", now.Add(-3*time.Hour))

		if err := queries.DeleteMediaAssetsByIDs(ctx, []uuid.UUID{activeOldID}); err != nil {
			t.Fatalf("DeleteMediaAssetsByIDs guard check: %v", err)
		}
		if !rowExists(activeOldID) {
			t.Fatal("DeleteMediaAssetsByIDs deleted an active media asset; expected status='deleted' guard")
		}
		if err := mux.ProcessTask(ctx, asynq.NewTask(platform.TaskTypeMediaCleanupOrphans, nil)); err != nil {
			t.Fatalf("cleanup with active old asset failed: %v", err)
		}
		if !rowExists(activeOldID) || !s3Fake.hasObject(activeOldKey) {
			t.Fatal("CleanupOrphanMedia deleted an active confirmed media asset")
		}

		// Race stale pending asset between ConfirmMedia and CleanupOrphanMedia across iterations.
		for iter := 0; iter < 6; iter++ {
			raceID := uuid.Must(uuid.NewV7())
			raceKey := fmt.Sprintf("users/%s/avatar/%s.png", ayse.User.ID, raceID)
			s3Fake.putObject(raceKey, validPNGHeader())
			insertAsset(raceID, raceKey, "pending", now.Add(-2*time.Hour))

			start := make(chan struct{})
			var wg sync.WaitGroup
			var confirmErr *platform.ErrorResponse
			var cleanErr error

			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, confirmErr = usersSvc.ConfirmMedia(ctx, ayse.User.ID, raceID)
			}()
			go func() {
				defer wg.Done()
				<-start
				_, cleanErr = usersSvc.CleanupOrphanMedia(ctx)
			}()
			close(start)
			wg.Wait()

			if cleanErr != nil {
				t.Fatalf("iter %d CleanupOrphanMedia failed: %v", iter, cleanErr)
			}
			if confirmErr == nil {
				// ConfirmMedia won: row MUST remain active and S3 object MUST still exist.
				var st string
				if err := pool.QueryRow(ctx, `SELECT status FROM media_assets WHERE id = $1`, raceID).Scan(&st); err != nil {
					t.Fatalf("iter %d confirmed asset row disappeared: %v", iter, err)
				}
				if st != "active" || !s3Fake.hasObject(raceKey) {
					t.Fatalf("iter %d confirmed asset corrupted: status=%q hasS3=%v", iter, st, s3Fake.hasObject(raceKey))
				}
			} else if confirmErr.GetStatus() != http.StatusNotFound {
				t.Fatalf("iter %d expected ConfirmMedia 200 or 404, got %d (%s)", iter, confirmErr.GetStatus(), confirmErr.ErrorBody.Message)
			}
		}
	})
}
