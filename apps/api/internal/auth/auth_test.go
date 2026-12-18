package auth_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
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
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	testJWTSecret = "0123456789abcdef0123456789abcdef-qafia-test-secret"
	testOrigin    = "http://localhost:5173"
)

func TestArgon2idPasswordHashing(t *testing.T) {
	h1, err := auth.HashPassword("my-secret-passphrase")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	h2, err := auth.HashPassword("my-secret-passphrase")
	if err != nil {
		t.Fatalf("HashPassword second: %v", err)
	}
	if h1 == h2 {
		t.Fatal("expected unique salts for identical passwords")
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("unexpected PHC format: %s", h1)
	}

	ok, err := auth.VerifyPassword("my-secret-passphrase", h1)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword valid = (%v, %v), want (true, nil)", ok, err)
	}

	ok, err = auth.VerifyPassword("wrong-passphrase", h1)
	if err != nil || ok {
		t.Fatalf("VerifyPassword wrong = (%v, %v), want (false, nil)", ok, err)
	}

	malformed := []string{
		"",
		"not-phc",
		"$argon2i$v=19$m=65536,t=3,p=2$abc$def",
		"$argon2id$v=18$m=65536,t=3,p=2$abc$def",
		"$argon2id$v=19$m=0,t=3,p=2$abc$def",
		"$argon2id$v=19$m=65536,t=3,p=2$!!!$def",
	}
	for _, m := range malformed {
		if ok, verifyErr := auth.VerifyPassword("pw", m); ok || verifyErr == nil {
			t.Errorf("expected error for malformed hash %q, got ok=%v err=%v", m, ok, verifyErr)
		}
	}
}

func TestJWTSignAndParse(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	uid := uuid.New()

	tok, err := auth.SignAccessToken(testJWTSecret, uid, "admin", 3, now)
	if err != nil {
		t.Fatalf("SignAccessToken: %v", err)
	}

	parsed, err := auth.ParseAccessToken(testJWTSecret, tok, now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("ParseAccessToken: %v", err)
	}
	if parsed.UserID != uid || parsed.Role != "admin" || parsed.TokenVersion != 3 {
		t.Fatalf("unexpected parsed claims: %+v", parsed)
	}

	// Expired token rejected.
	if _, err := auth.ParseAccessToken(testJWTSecret, tok, now.Add(16*time.Minute)); err == nil {
		t.Fatal("expected expired token to be rejected")
	}

	// Wrong secret rejected.
	if _, err := auth.ParseAccessToken("wrong-secret-0123456789abcdef0123456789abcdef", tok, now); err == nil {
		t.Fatal("expected wrong secret to be rejected")
	}

	// Non-HS256 alg=none rejected.
	noneTok := jwt.NewWithClaims(jwt.SigningMethodNone, auth.AccessClaims{
		Role:         "admin",
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uid.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
		},
	})
	noneStr, err := noneTok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none jwt: %v", err)
	}
	if _, err := auth.ParseAccessToken(testJWTSecret, noneStr, now); err == nil {
		t.Fatal("expected alg=none token to be rejected")
	}

	// RS256 rejected.
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	rsTok := jwt.NewWithClaims(jwt.SigningMethodRS256, auth.AccessClaims{
		Role:         "admin",
		TokenVersion: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uid.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
		},
	})
	rsStr, err := rsTok.SignedString(privKey)
	if err != nil {
		t.Fatalf("sign rs256 jwt: %v", err)
	}
	if _, err := auth.ParseAccessToken(testJWTSecret, rsStr, now); err == nil {
		t.Fatal("expected RS256 token to be rejected")
	}
}

func TestValidateRegisterInput(t *testing.T) {
	valid := auth.RegisterInput{
		Email:             "  Mir.Taqi@Example.COM ",
		Username:          " Mir_Taqi_1 ",
		DisplayName:       "  Mir Taqi Mir  ",
		Password:          "my-secret-passphrase",
		PrimaryLanguage:   "ur",
		SelectedLanguages: []string{"ur", "en"},
		AgeConfirmed:      true,
		TermsAccepted:     true,
	}
	clean, fields := auth.ValidateRegisterInput(valid)
	if len(fields) > 0 {
		t.Fatalf("expected valid input, got fields=%+v", fields)
	}
	if clean.Email != "mir.taqi@example.com" || clean.Username != "mir_taqi_1" || clean.DisplayName != "Mir Taqi Mir" {
		t.Fatalf("unexpected normalized values: %+v", clean)
	}

	cases := []struct {
		name      string
		mutate    func(*auth.RegisterInput)
		wantField string
	}{
		{"invalid email", func(in *auth.RegisterInput) { in.Email = "not-an-email" }, "email"},
		{"display name in email", func(in *auth.RegisterInput) { in.Email = "Poet <poet@example.com>" }, "email"},
		{"email over 254 chars", func(in *auth.RegisterInput) { in.Email = strings.Repeat("a", 245) + "@example.com" }, "email"},
		{"bad username chars", func(in *auth.RegisterInput) { in.Username = "bad-user!" }, "username"},
		{"short username", func(in *auth.RegisterInput) { in.Username = "ab" }, "username"},
		{"blank display name", func(in *auth.RegisterInput) { in.DisplayName = "   " }, "displayName"},
		{"long display name", func(in *auth.RegisterInput) { in.DisplayName = strings.Repeat("ش", 61) }, "displayName"},
		{"7-byte password", func(in *auth.RegisterInput) { in.Password = "1234567" }, "password"},
		{"129-byte password", func(in *auth.RegisterInput) { in.Password = strings.Repeat("p", 129) }, "password"},
		{"empty selectedLanguages", func(in *auth.RegisterInput) { in.SelectedLanguages = nil }, "selectedLanguages"},
		{"duplicate selectedLanguages", func(in *auth.RegisterInput) { in.SelectedLanguages = []string{"en", "EN"} }, "selectedLanguages"},
		{"6 selectedLanguages", func(in *auth.RegisterInput) { in.SelectedLanguages = []string{"en", "ur", "tr", "bn", "ar", "fa"} }, "selectedLanguages"},
		{"primary missing from selected", func(in *auth.RegisterInput) { in.PrimaryLanguage = "tr" }, "primaryLanguage"},
		{"ageConfirmed false", func(in *auth.RegisterInput) { in.AgeConfirmed = false }, "ageConfirmed"},
		{"termsAccepted false", func(in *auth.RegisterInput) { in.TermsAccepted = false }, "termsAccepted"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := valid
			tc.mutate(&in)
			_, gotFields := auth.ValidateRegisterInput(in)
			if len(gotFields[tc.wantField]) == 0 {
				t.Fatalf("expected validation error on %q, got fields=%+v", tc.wantField, gotFields)
			}
		})
	}
}

func TestValidateCookieCSRF(t *testing.T) {
	allowed := []string{"http://localhost:5173", "https://qafia.app"}

	makeReq := func(csrf, origin string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		if csrf != "" {
			req.Header.Set(auth.RequiredCSRFHeader, csrf)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		return req
	}

	if errResp := auth.ValidateCookieCSRF(makeReq("QafiaWeb", "http://localhost:5173"), allowed); errResp != nil {
		t.Fatalf("expected valid CSRF/Origin to pass, got %+v", errResp)
	}
	if errResp := auth.ValidateCookieCSRF(makeReq("QafiaWeb", "HTTPS://QAFIA.APP/"), allowed); errResp != nil {
		t.Fatalf("expected normalized origin to pass, got %+v", errResp)
	}

	bad := []*http.Request{
		makeReq("", "http://localhost:5173"),
		makeReq("OtherClient", "http://localhost:5173"),
		makeReq("QafiaWeb", ""),
		makeReq("QafiaWeb", "null"),
		makeReq("QafiaWeb", "https://evil.example"),
	}
	for i, req := range bad {
		errResp := auth.ValidateCookieCSRF(req, allowed)
		if errResp == nil || errResp.GetStatus() != http.StatusBadRequest || errResp.ErrorBody.Code != platform.CodeBadRequest {
			t.Errorf("case %d: expected 400 BAD_REQUEST, got %+v", i, errResp)
		}
	}
}

func TestAuthIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_auth_test"),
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

	pgConnStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, pgConnStr); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(redisContainer); termErr != nil {
			t.Errorf("terminate redis container: %v", termErr)
		}
	})

	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, pgConnStr)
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

	logger := platform.NewLogger(io.Discard)
	queries := db.New(pool)
	limiter := platform.NewRateLimiter(redisClient, logger)
	enqueuer := &fakeTaskEnqueuer{}
	googleVerifier := &fakeGoogleVerifier{tokens: make(map[string]auth.GoogleClaims)}
	svc := auth.NewService(pool, queries, testJWTSecret, enqueuer, logger)
	svc.WithGoogleOAuth(googleVerifier, "test-google-client-id")

	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		defer clockMu.Unlock()
		now = now.Add(d)
	}
	svc.WithClock(clock)
	limiter.WithClock(clock)

	cfg := platform.Config{
		AppEnv:          "development",
		AllowedOrigins:  []string{testOrigin},
		CookieSecure:    false,
		JWTAccessSecret: testJWTSecret,
	}

	router := platform.NewRouter(platform.Dependencies{
		Config:      cfg,
		Logger:      logger,
		DB:          pool,
		Redis:       platform.RedisPinger{Client: redisClient},
		Queries:     queries,
		Metrics:     platform.NewMetrics(),
		RateLimiter: limiter,
		RegisterV1: func(v1 *huma.Group) {
			auth.RegisterRoutes(v1, svc, limiter, cfg)

			huma.Register(v1, huma.Operation{
				OperationID: "test-optional-auth",
				Method:      http.MethodGet,
				Path:        "/test-guards/optional",
				Middlewares: huma.Middlewares{auth.OptionalAuth(svc)},
			}, func(ctx context.Context, _ *struct{}) (*struct {
				Body struct {
					Authed bool `json:"authed"`
				}
			}, error) {
				_, ok := auth.PrincipalFromContext(ctx)
				out := &struct {
					Body struct {
						Authed bool `json:"authed"`
					}
				}{}
				out.Body.Authed = ok
				return out, nil
			})

			huma.Register(v1, huma.Operation{
				OperationID: "test-verified-auth",
				Method:      http.MethodGet,
				Path:        "/test-guards/verified",
				Middlewares: huma.Middlewares{auth.RequireVerifiedAuth(svc)},
			}, func(_ context.Context, _ *struct{}) (*struct{}, error) {
				return &struct{}{}, nil
			})

			huma.Register(v1, huma.Operation{
				OperationID: "test-admin-auth",
				Method:      http.MethodGet,
				Path:        "/test-guards/admin",
				Middlewares: huma.Middlewares{auth.RequireAdmin(svc)},
			}, func(_ context.Context, _ *struct{}) (*struct{}, error) {
				return &struct{}{}, nil
			})
		},
	})

	doJSON := func(method, path, ip string, body any, bearer string, cookie *http.Cookie, csrf bool) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != nil {
			raw, marshalErr := json.Marshal(body)
			if marshalErr != nil {
				t.Fatalf("marshal request: %v", marshalErr)
			}
			reader = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, path, reader)
		req.RemoteAddr = ip
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf {
			req.Header.Set(auth.RequiredCSRFHeader, auth.RequiredCSRFValue)
			req.Header.Set("Origin", testOrigin)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	var registeredUserID uuid.UUID
	var accessToken string
	var cookieT1 *http.Cookie

	t.Run("register happy path, cookie flags, notification_preferences, and anti-enumeration", func(t *testing.T) {
		rec := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.1:1001", map[string]any{
			"email":             "Mir.Taqi@Example.com",
			"username":          "Mir_Taqi",
			"displayName":       "Mir Taqi",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "ur",
			"selectedLanguages": []string{"ur", "en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)

		if rec.Code != http.StatusCreated {
			t.Fatalf("register status = %d, want 201; body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "password_hash") || strings.Contains(rec.Body.String(), "$argon2id$") {
			t.Fatalf("password hash leaked in register response: %s", rec.Body.String())
		}

		var body struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal register response: %v", err)
		}
		if body.Data.AccessToken == "" || body.Data.ExpiresIn != 900 || body.Data.User.Username != "mir_taqi" || body.Data.User.Email != "mir.taqi@example.com" || body.Data.User.Role != "user" {
			t.Fatalf("unexpected register payload: %+v", body.Data)
		}
		registeredUserID = body.Data.User.ID
		accessToken = body.Data.AccessToken

		cookieT1 = findCookie(rec.Result().Cookies(), auth.RefreshCookieName)
		if cookieT1 == nil || cookieT1.Value == "" {
			t.Fatal("expected qafia_refresh cookie on register")
		}
		if !cookieT1.HttpOnly || cookieT1.SameSite != http.SameSiteLaxMode || cookieT1.Path != auth.RefreshCookiePath {
			t.Fatalf("unexpected cookie attributes: %+v", cookieT1)
		}

		var prefsCount int
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM notification_preferences WHERE user_id = $1", registeredUserID).Scan(&prefsCount); err != nil {
			t.Fatalf("query notification_preferences: %v", err)
		}
		if prefsCount != 1 {
			t.Fatalf("notification_preferences count = %d, want 1", prefsCount)
		}

		// Duplicate username -> 409 USERNAME_TAKEN.
		dupUser := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.2:1001", map[string]any{
			"email":             "other@example.com",
			"username":          "mir_taqi",
			"displayName":       "Other",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		assertErrorCode(t, dupUser, http.StatusConflict, platform.CodeUsernameTaken)

		// Duplicate email (mixed-case) -> 409 REGISTRATION_CONFLICT.
		dupEmail := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.3:1001", map[string]any{
			"email":             "MIR.TAQI@example.com",
			"username":          "other_poet",
			"displayName":       "Other",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		assertErrorCode(t, dupEmail, http.StatusConflict, platform.CodeRegistrationConflict)

		// Unknown language code -> 422 VALIDATION_ERROR.
		badLang := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.4:1001", map[string]any{
			"email":             "xx@example.com",
			"username":          "xx_poet",
			"displayName":       "XX",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "xx",
			"selectedLanguages": []string{"xx"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		assertErrorCode(t, badLang, http.StatusUnprocessableEntity, platform.CodeValidationError)
	})

	t.Run("login, Google-only null password, and post-password suspension check", func(t *testing.T) {
		// Valid login.
		okRec := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.5:1001", map[string]any{
			"email":    "MIR.TAQI@example.com",
			"password": "my-secret-passphrase",
		}, "", nil, false)
		if okRec.Code != http.StatusOK {
			t.Fatalf("login status = %d, want 200; body=%s", okRec.Code, okRec.Body.String())
		}
		cookieT1 = findCookie(okRec.Result().Cookies(), auth.RefreshCookieName)
		if cookieT1 == nil || cookieT1.Value == "" {
			t.Fatal("expected qafia_refresh cookie on login")
		}

		// Unknown email -> 401 INVALID_CREDENTIALS.
		unknownRec := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.6:1001", map[string]any{
			"email":    "nobody@example.com",
			"password": "my-secret-passphrase",
		}, "", nil, false)
		assertErrorCode(t, unknownRec, http.StatusUnauthorized, platform.CodeInvalidCredentials)

		// Wrong password -> 401 INVALID_CREDENTIALS.
		wrongRec := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.7:1001", map[string]any{
			"email":    "mir.taqi@example.com",
			"password": "wrong-password",
		}, "", nil, false)
		assertErrorCode(t, wrongRec, http.StatusUnauthorized, platform.CodeInvalidCredentials)

		// Google-only user (password_hash IS NULL) -> 401 INVALID_CREDENTIALS.
		googleUserID := uuid.New()
		_, execErr := pool.Exec(ctx, `
			INSERT INTO users (id, email, username, display_name, password_hash, google_sub, email_verified, age_confirmed_at, terms_accepted_at)
			VALUES ($1, 'google@example.com', 'google_poet', 'Google Poet', NULL, 'gsub-123', TRUE, NOW(), NOW())
		`, googleUserID)
		if execErr != nil {
			t.Fatalf("insert google-only user: %v", execErr)
		}
		googleRec := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.8:1001", map[string]any{
			"email":    "google@example.com",
			"password": "any-password",
		}, "", nil, false)
		assertErrorCode(t, googleRec, http.StatusUnauthorized, platform.CodeInvalidCredentials)

		// Suspend user: wrong password STILL returns 401, valid password returns 403 ACCOUNT_SUSPENDED.
		setStatus(ctx, t, pool, registeredUserID, "suspended")
		t.Cleanup(func() { setStatus(ctx, t, pool, registeredUserID, "active") })

		suspWrong := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.9:1001", map[string]any{
			"email":    "mir.taqi@example.com",
			"password": "wrong-password",
		}, "", nil, false)
		assertErrorCode(t, suspWrong, http.StatusUnauthorized, platform.CodeInvalidCredentials)

		suspRight := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.10:1001", map[string]any{
			"email":    "mir.taqi@example.com",
			"password": "my-secret-passphrase",
		}, "", nil, false)
		assertErrorCode(t, suspRight, http.StatusForbidden, platform.CodeAccountSuspended)

		setStatus(ctx, t, pool, registeredUserID, "active")
	})

	t.Run("refresh rotation, family reuse detection, and expiry", func(t *testing.T) {
		// Missing CSRF -> 400 BAD_REQUEST.
		noCSRF := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.11:1001", nil, "", cookieT1, false)
		assertErrorCode(t, noCSRF, http.StatusBadRequest, platform.CodeBadRequest)

		// Missing cookie -> 401 UNAUTHENTICATED.
		noCookie := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.12:1001", nil, "", nil, true)
		assertErrorCode(t, noCookie, http.StatusUnauthorized, platform.CodeUnauthenticated)

		// Rotate T1 -> T2.
		rotRec := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.13:1001", nil, "", cookieT1, true)
		if rotRec.Code != http.StatusOK {
			t.Fatalf("refresh T1 status = %d, want 200; body=%s", rotRec.Code, rotRec.Body.String())
		}
		cookieT2 := findCookie(rotRec.Result().Cookies(), auth.RefreshCookieName)
		if cookieT2 == nil || cookieT2.Value == "" || cookieT2.Value == cookieT1.Value {
			t.Fatalf("expected new rotated cookie T2, got %+v", cookieT2)
		}

		// Replay T1 -> 401 TOKEN_REUSE_DETECTED, clears cookie, revokes family.
		replayT1 := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.14:1001", nil, "", cookieT1, true)
		assertErrorCode(t, replayT1, http.StatusUnauthorized, platform.CodeTokenReuseDetected)
		cleared := findCookie(replayT1.Result().Cookies(), auth.RefreshCookieName)
		if cleared == nil || cleared.MaxAge != -1 {
			t.Fatalf("expected cleared refresh cookie on reuse detection, got %+v", cleared)
		}

		// Subsequent refresh with T2 (same family) -> 401 TOKEN_REUSE_DETECTED.
		useT2 := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.15:1001", nil, "", cookieT2, true)
		assertErrorCode(t, useT2, http.StatusUnauthorized, platform.CodeTokenReuseDetected)

		// Expired refresh token -> 401 UNAUTHENTICATED.
		expiredRaw, expiredHash, genErr := auth.GenerateRefreshToken()
		if genErr != nil {
			t.Fatalf("GenerateRefreshToken: %v", genErr)
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO refresh_tokens (id, user_id, family_id, token_hash, expires_at)
			VALUES ($1, $2, $3, $4, $5)
		`, uuid.New(), registeredUserID, uuid.New(), expiredHash, clock().Add(-1*time.Minute))
		if err != nil {
			t.Fatalf("insert expired refresh token: %v", err)
		}
		expiredRec := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.16:1001", nil, "", &http.Cookie{
			Name:  auth.RefreshCookieName,
			Value: expiredRaw,
		}, true)
		assertErrorCode(t, expiredRec, http.StatusUnauthorized, platform.CodeUnauthenticated)
	})

	t.Run("logout clears cookie and revokes token family", func(t *testing.T) {
		loginRec := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.17:1001", map[string]any{
			"email":    "mir.taqi@example.com",
			"password": "my-secret-passphrase",
		}, "", nil, false)
		if loginRec.Code != http.StatusOK {
			t.Fatalf("login status = %d, want 200", loginRec.Code)
		}
		sessCookie := findCookie(loginRec.Result().Cookies(), auth.RefreshCookieName)

		logoutRec := doJSON(http.MethodPost, "/api/v1/auth/logout", "198.51.100.18:1001", nil, "", sessCookie, true)
		if logoutRec.Code != http.StatusNoContent {
			t.Fatalf("logout status = %d, want 204; body=%s", logoutRec.Code, logoutRec.Body.String())
		}
		cleared := findCookie(logoutRec.Result().Cookies(), auth.RefreshCookieName)
		if cleared == nil || cleared.MaxAge != -1 || cleared.Path != auth.RefreshCookiePath || !cleared.HttpOnly {
			t.Fatalf("expected cleared refresh cookie on logout, got %+v", cleared)
		}

		// Reusing logged-out cookie fails.
		reuseAfterLogout := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.19:1001", nil, "", sessCookie, true)
		assertErrorCode(t, reuseAfterLogout, http.StatusUnauthorized, platform.CodeTokenReuseDetected)
	})

	t.Run("GET /auth/me and auth guards", func(t *testing.T) {
		// Unauthenticated /auth/me -> 401 UNAUTHENTICATED.
		noAuth := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.20:1001", nil, "", nil, false)
		assertErrorCode(t, noAuth, http.StatusUnauthorized, platform.CodeUnauthenticated)

		// OptionalAuth without token -> 200 authed=false; invalid token -> 401; valid token -> 200 authed=true.
		optAnon := doJSON(http.MethodGet, "/api/v1/test-guards/optional", "198.51.100.20:1001", nil, "", nil, false)
		if optAnon.Code != http.StatusOK || !strings.Contains(optAnon.Body.String(), `"authed":false`) {
			t.Fatalf("optional anon unexpected: %d %s", optAnon.Code, optAnon.Body.String())
		}
		optBad := doJSON(http.MethodGet, "/api/v1/test-guards/optional", "198.51.100.20:1001", nil, "invalid.jwt.token", nil, false)
		assertErrorCode(t, optBad, http.StatusUnauthorized, platform.CodeUnauthenticated)
		optGood := doJSON(http.MethodGet, "/api/v1/test-guards/optional", "198.51.100.20:1001", nil, accessToken, nil, false)
		if optGood.Code != http.StatusOK || !strings.Contains(optGood.Body.String(), `"authed":true`) {
			t.Fatalf("optional authed unexpected: %d %s", optGood.Code, optGood.Body.String())
		}

		// Valid /auth/me -> 200 PrivateUserDTO without password_hash.
		meRec := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.20:1001", nil, accessToken, nil, false)
		if meRec.Code != http.StatusOK {
			t.Fatalf("GET /auth/me status = %d, want 200; body=%s", meRec.Code, meRec.Body.String())
		}
		if strings.Contains(meRec.Body.String(), "password_hash") || strings.Contains(meRec.Body.String(), "$argon2id$") {
			t.Fatalf("password hash leaked in /auth/me: %s", meRec.Body.String())
		}

		// RequireVerifiedAuth: unverified -> 403 EMAIL_NOT_VERIFIED; verified -> 204.
		unverRec := doJSON(http.MethodGet, "/api/v1/test-guards/verified", "198.51.100.20:1001", nil, accessToken, nil, false)
		assertErrorCode(t, unverRec, http.StatusForbidden, platform.CodeEmailNotVerified)

		if _, err := pool.Exec(ctx, "UPDATE users SET email_verified = TRUE WHERE id = $1", registeredUserID); err != nil {
			t.Fatalf("verify user email: %v", err)
		}
		verRec := doJSON(http.MethodGet, "/api/v1/test-guards/verified", "198.51.100.20:1001", nil, accessToken, nil, false)
		if verRec.Code != http.StatusNoContent {
			t.Fatalf("verified guard status = %d, want 204; body=%s", verRec.Code, verRec.Body.String())
		}

		// RequireAdmin: role=user -> 403 FORBIDDEN; role=admin -> 204.
		nonAdminRec := doJSON(http.MethodGet, "/api/v1/test-guards/admin", "198.51.100.20:1001", nil, accessToken, nil, false)
		assertErrorCode(t, nonAdminRec, http.StatusForbidden, platform.CodeForbidden)

		if _, err := pool.Exec(ctx, "UPDATE users SET role = 'admin' WHERE id = $1", registeredUserID); err != nil {
			t.Fatalf("promote admin: %v", err)
		}
		adminRec := doJSON(http.MethodGet, "/api/v1/test-guards/admin", "198.51.100.20:1001", nil, accessToken, nil, false)
		if adminRec.Code != http.StatusNoContent {
			t.Fatalf("admin guard status = %d, want 204; body=%s", adminRec.Code, adminRec.Body.String())
		}

		// Suspending user immediately blocks active JWT -> 403 ACCOUNT_SUSPENDED.
		setStatus(ctx, t, pool, registeredUserID, "suspended")
		suspMe := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.20:1001", nil, accessToken, nil, false)
		assertErrorCode(t, suspMe, http.StatusForbidden, platform.CodeAccountSuspended)
		setStatus(ctx, t, pool, registeredUserID, "active")

		// Incrementing token_version invalidates active JWT -> 401 UNAUTHENTICATED.
		if _, err := pool.Exec(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id = $1", registeredUserID); err != nil {
			t.Fatalf("bump token_version: %v", err)
		}
		staleJWT := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.20:1001", nil, accessToken, nil, false)
		assertErrorCode(t, staleJWT, http.StatusUnauthorized, platform.CodeUnauthenticated)
	})

	t.Run("email verification and resend verification", func(t *testing.T) {
		enqueuer.reset()
		regRec := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.30:1001", map[string]any{
			"email":             "verify.poet@example.com",
			"username":          "verify_poet",
			"displayName":       "Verify Poet",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if regRec.Code != http.StatusCreated {
			t.Fatalf("register status = %d, want 201; body=%s", regRec.Code, regRec.Body.String())
		}
		var regBody struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(regRec.Body.Bytes(), &regBody); err != nil {
			t.Fatalf("unmarshal register: %v", err)
		}
		verifyUID := regBody.Data.User.ID
		verifyAccess := regBody.Data.AccessToken

		if len(enqueuer.verifyEmails) != 1 || enqueuer.verifyEmails[0].Token == "" {
			t.Fatalf("expected 1 enqueued verification email, got %+v", enqueuer.verifyEmails)
		}
		firstToken := enqueuer.verifyEmails[0].Token

		// Verify SHA-256 token hash exists in auth_tokens.
		var storedHash string
		if err := pool.QueryRow(ctx, `SELECT token_hash FROM auth_tokens WHERE user_id = $1 AND purpose = 'email_verify' AND consumed_at IS NULL`, verifyUID).Scan(&storedHash); err != nil {
			t.Fatalf("query auth_tokens: %v", err)
		}
		if storedHash != auth.HashToken(firstToken) {
			t.Fatalf("stored hash mismatch")
		}

		// Resend verification -> invalidates firstToken and issues secondToken.
		resendRec := doJSON(http.MethodPost, "/api/v1/auth/resend-verification", "198.51.100.31:1001", nil, verifyAccess, nil, false)
		if resendRec.Code != http.StatusOK {
			t.Fatalf("resend status = %d, want 200; body=%s", resendRec.Code, resendRec.Body.String())
		}
		var resendBody struct {
			Data auth.ResendVerificationDTO `json:"data"`
		}
		if err := json.Unmarshal(resendRec.Body.Bytes(), &resendBody); err != nil {
			t.Fatalf("unmarshal resend: %v", err)
		}
		if !resendBody.Data.Sent || resendBody.Data.AlreadyVerified {
			t.Fatalf("unexpected resend payload: %+v", resendBody.Data)
		}
		if len(enqueuer.verifyEmails) != 2 {
			t.Fatalf("expected 2 verification emails after resend, got %d", len(enqueuer.verifyEmails))
		}
		secondToken := enqueuer.verifyEmails[1].Token

		// Old token rejected -> 400 BAD_REQUEST.
		oldRec := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.32:1001", map[string]any{
			"token": firstToken,
		}, "", nil, false)
		assertErrorCode(t, oldRec, http.StatusBadRequest, platform.CodeBadRequest)

		// Unknown & empty token rejected -> 400 BAD_REQUEST.
		unkRec := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.33:1001", map[string]any{
			"token": "nonexistent-token",
		}, "", nil, false)
		assertErrorCode(t, unkRec, http.StatusBadRequest, platform.CodeBadRequest)
		emptyRec := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.33:1001", map[string]any{
			"token": "",
		}, "", nil, false)
		assertErrorCode(t, emptyRec, http.StatusBadRequest, platform.CodeBadRequest)

		// Valid secondToken verifies user.
		okVerify := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.35:1001", map[string]any{
			"token": secondToken,
		}, "", nil, false)
		if okVerify.Code != http.StatusOK || !strings.Contains(okVerify.Body.String(), `"verified":true`) {
			t.Fatalf("verify-email unexpected response: %d %s", okVerify.Code, okVerify.Body.String())
		}

		// Reuse of secondToken rejected -> 400 BAD_REQUEST.
		reuseVerify := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.36:1001", map[string]any{
			"token": secondToken,
		}, "", nil, false)
		assertErrorCode(t, reuseVerify, http.StatusBadRequest, platform.CodeBadRequest)

		// Resend when already verified -> 200 alreadyVerified=true no-op.
		alreadyRec := doJSON(http.MethodPost, "/api/v1/auth/resend-verification", "198.51.100.37:1001", nil, verifyAccess, nil, false)
		if alreadyRec.Code != http.StatusOK || !strings.Contains(alreadyRec.Body.String(), `"alreadyVerified":true`) {
			t.Fatalf("already verified resend unexpected: %d %s", alreadyRec.Code, alreadyRec.Body.String())
		}

		// F-13: Enqueuer outage on resend commits token before enqueue and returns 503; retry after recovery succeeds and verifies.
		enqueuer.reset()
		outageReg := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.34:1001", map[string]any{
			"email":             "resend.outage@example.com",
			"username":          "resend_outage_poet",
			"displayName":       "Resend Outage",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if outageReg.Code != http.StatusCreated {
			t.Fatalf("register outage user status = %d", outageReg.Code)
		}
		var outageWrap struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(outageReg.Body.Bytes(), &outageWrap)
		outageInitialToken := enqueuer.verifyEmails[0].Token

		enqueuer.setErr(errors.New("redis down"))
		failResend := doJSON(http.MethodPost, "/api/v1/auth/resend-verification", "198.51.100.34:1001", nil, outageWrap.Data.AccessToken, nil, false)
		assertErrorCode(t, failResend, http.StatusServiceUnavailable, platform.CodeServiceUnavailable)
		enqueuer.setErr(nil)

		// Because F-13 commits before enqueueing, the superseded initial token is invalidated even on enqueue failure,
		// and retrying resend once the enqueuer recovers issues a valid fresh token.
		assertErrorCode(t, doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.34:1001", map[string]any{
			"token": outageInitialToken,
		}, "", nil, false), http.StatusBadRequest, platform.CodeBadRequest)

		retryResend := doJSON(http.MethodPost, "/api/v1/auth/resend-verification", "198.51.100.34:1001", nil, outageWrap.Data.AccessToken, nil, false)
		if retryResend.Code != http.StatusOK {
			t.Fatalf("retry resend after recovery status = %d %s, want 200", retryResend.Code, retryResend.Body.String())
		}
		recoveredToken := enqueuer.verifyEmails[len(enqueuer.verifyEmails)-1].Token
		recoveredVerify := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.34:1001", map[string]any{
			"token": recoveredToken,
		}, "", nil, false)
		if recoveredVerify.Code != http.StatusOK || !strings.Contains(recoveredVerify.Body.String(), `"verified":true`) {
			t.Fatalf("verify recovered token unexpected response: %d %s", recoveredVerify.Code, recoveredVerify.Body.String())
		}

		// Expired verification token (>24h via clock override) -> 400 BAD_REQUEST.
		enqueuer.reset()
		expReg := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.38:1001", map[string]any{
			"email":             "expired.verify@example.com",
			"username":          "expired_verify",
			"displayName":       "Expired Verify",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if expReg.Code != http.StatusCreated {
			t.Fatalf("exp register status = %d, want 201", expReg.Code)
		}
		expToken := enqueuer.verifyEmails[0].Token
		advanceClock(24*time.Hour + time.Minute)
		expRec := doJSON(http.MethodPost, "/api/v1/auth/verify-email", "198.51.100.39:1001", map[string]any{
			"token": expToken,
		}, "", nil, false)
		assertErrorCode(t, expRec, http.StatusBadRequest, platform.CodeBadRequest)
	})

	t.Run("password recovery and change password", func(t *testing.T) {
		enqueuer.reset()
		// Register active user and a second suspended user.
		regRec := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.40:1001", map[string]any{
			"email":             "recover.poet@example.com",
			"username":          "recover_poet",
			"displayName":       "Recover Poet",
			"password":          "initial-passphrase-1",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if regRec.Code != http.StatusCreated {
			t.Fatalf("register recover user status = %d, want 201", regRec.Code)
		}
		var regBody struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(regRec.Body.Bytes(), &regBody); err != nil {
			t.Fatalf("unmarshal recover reg: %v", err)
		}
		recUID := regBody.Data.User.ID
		oldAccess := regBody.Data.AccessToken
		oldCookie := findCookie(regRec.Result().Cookies(), auth.RefreshCookieName)

		suspReg := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.41:1001", map[string]any{
			"email":             "suspended.recover@example.com",
			"username":          "suspended_rec",
			"displayName":       "Suspended Rec",
			"password":          "initial-passphrase-2",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if suspReg.Code != http.StatusCreated {
			t.Fatalf("register suspended user status = %d", suspReg.Code)
		}
		var suspBody struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(suspReg.Body.Bytes(), &suspBody)
		setStatus(ctx, t, pool, suspBody.Data.User.ID, "suspended")

		enqueuer.reset()

		// Invalid email -> 422 VALIDATION_ERROR.
		badForgot := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", "198.51.100.42:1001", map[string]any{
			"email": "not-an-email",
		}, "", nil, false)
		assertErrorCode(t, badForgot, http.StatusUnprocessableEntity, platform.CodeValidationError)

		// Unknown email, suspended user, active user -> identical 200 OK; only active user receives token.
		unkForgot := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", "198.51.100.43:1001", map[string]any{
			"email": "nobody@example.com",
		}, "", nil, false)
		suspForgot := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", "198.51.100.44:1001", map[string]any{
			"email": "suspended.recover@example.com",
		}, "", nil, false)
		actForgot := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", "198.51.100.45:1001", map[string]any{
			"email": "RECOVER.POET@example.com",
		}, "", nil, false)
		if unkForgot.Code != http.StatusOK || suspForgot.Code != http.StatusOK || actForgot.Code != http.StatusOK {
			t.Fatalf("forgot-password statuses = (%d, %d, %d), want all 200", unkForgot.Code, suspForgot.Code, actForgot.Code)
		}
		if unkForgot.Body.String() != suspForgot.Body.String() || suspForgot.Body.String() != actForgot.Body.String() {
			t.Fatalf("forgot-password bodies differ: %s vs %s vs %s", unkForgot.Body.String(), suspForgot.Body.String(), actForgot.Body.String())
		}
		if len(enqueuer.resetEmails) != 1 || enqueuer.resetEmails[0].UserID != recUID {
			t.Fatalf("expected exactly 1 reset email for active user, got %+v", enqueuer.resetEmails)
		}
		resetTok1 := enqueuer.resetEmails[0].Token

		// Short newPassword -> 422; empty/unknown token -> 400.
		shortReset := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.46:1001", map[string]any{
			"token":       resetTok1,
			"newPassword": "short",
		}, "", nil, false)
		assertErrorCode(t, shortReset, http.StatusUnprocessableEntity, platform.CodeValidationError)

		emptyTokReset := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.46:1001", map[string]any{
			"token":       "",
			"newPassword": "valid-new-password",
		}, "", nil, false)
		assertErrorCode(t, emptyTokReset, http.StatusBadRequest, platform.CodeBadRequest)

		// Suspended user reset token -> 403 ACCOUNT_SUSPENDED.
		suspResetTok, suspResetHash, _ := auth.GenerateOpaqueToken()
		_, err := pool.Exec(ctx, `
			INSERT INTO auth_tokens (id, user_id, purpose, token_hash, expires_at)
			VALUES ($1, $2, 'password_reset', $3, $4)
		`, uuid.New(), suspBody.Data.User.ID, suspResetHash, clock().Add(15*time.Minute))
		if err != nil {
			t.Fatalf("insert suspended reset token: %v", err)
		}
		suspResetRec := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.47:1001", map[string]any{
			"token":       suspResetTok,
			"newPassword": "valid-new-password",
		}, "", nil, false)
		assertErrorCode(t, suspResetRec, http.StatusForbidden, platform.CodeAccountSuspended)

		// Expired reset token (>30m) -> 400 BAD_REQUEST.
		advanceClock(31 * time.Minute)
		expResetRec := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.48:1001", map[string]any{
			"token":       resetTok1,
			"newPassword": "valid-new-password",
		}, "", nil, false)
		assertErrorCode(t, expResetRec, http.StatusBadRequest, platform.CodeBadRequest)

		// Re-issue fresh reset token -> succeeds, bumps token_version, revokes all refresh tokens.
		enqueuer.reset()
		reForgot := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", "198.51.100.49:1001", map[string]any{
			"email": "recover.poet@example.com",
		}, "", nil, false)
		if reForgot.Code != http.StatusOK || len(enqueuer.resetEmails) != 1 {
			t.Fatalf("re-forgot failed: %d", reForgot.Code)
		}
		resetTok2 := enqueuer.resetEmails[0].Token

		okReset := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.50:1001", map[string]any{
			"token":       resetTok2,
			"newPassword": "reset-passphrase-2",
		}, "", nil, false)
		if okReset.Code != http.StatusOK || !strings.Contains(okReset.Body.String(), `"reset":true`) {
			t.Fatalf("reset-password unexpected: %d %s", okReset.Code, okReset.Body.String())
		}

		// Reused resetTok2 -> 400.
		reuseReset := doJSON(http.MethodPost, "/api/v1/auth/reset-password", "198.51.100.51:1001", map[string]any{
			"token":       resetTok2,
			"newPassword": "another-password-3",
		}, "", nil, false)
		assertErrorCode(t, reuseReset, http.StatusBadRequest, platform.CodeBadRequest)

		// Old access JWT invalidated, old refresh token revoked.
		oldMe := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.52:1001", nil, oldAccess, nil, false)
		assertErrorCode(t, oldMe, http.StatusUnauthorized, platform.CodeUnauthenticated)
		oldRef := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.52:1001", nil, "", oldCookie, true)
		assertErrorCode(t, oldRef, http.StatusUnauthorized, platform.CodeTokenReuseDetected)

		// Login with new password succeeds across two independent sessions (A & B).
		loginA := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.53:1001", map[string]any{
			"email":    "recover.poet@example.com",
			"password": "reset-passphrase-2",
		}, "", nil, false)
		loginB := doJSON(http.MethodPost, "/api/v1/auth/login", "198.51.100.54:1001", map[string]any{
			"email":    "recover.poet@example.com",
			"password": "reset-passphrase-2",
		}, "", nil, false)
		if loginA.Code != http.StatusOK || loginB.Code != http.StatusOK {
			t.Fatalf("login A/B failed: %d / %d", loginA.Code, loginB.Code)
		}
		var sessA auth.SessionDTO
		var wrapA struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(loginA.Body.Bytes(), &wrapA)
		sessA = wrapA.Data
		cookieA := findCookie(loginA.Result().Cookies(), auth.RefreshCookieName)
		cookieB := findCookie(loginB.Result().Cookies(), auth.RefreshCookieName)

		// Change password with wrong current password -> 401.
		wrongChg := doJSON(http.MethodPost, "/api/v1/auth/change-password", "198.51.100.55:1001", map[string]any{
			"currentPassword": "wrong-password",
			"newPassword":     "changed-passphrase-3",
		}, sessA.AccessToken, cookieA, false)
		assertErrorCode(t, wrongChg, http.StatusUnauthorized, platform.CodeInvalidCredentials)

		// Change password with valid currentPassword + cookieA -> returns fresh SessionDTO, preserves cookieA, revokes cookieB.
		okChg := doJSON(http.MethodPost, "/api/v1/auth/change-password", "198.51.100.56:1001", map[string]any{
			"currentPassword": "reset-passphrase-2",
			"newPassword":     "changed-passphrase-3",
		}, sessA.AccessToken, cookieA, false)
		if okChg.Code != http.StatusOK {
			t.Fatalf("change-password status = %d, want 200; body=%s", okChg.Code, okChg.Body.String())
		}
		if findCookie(okChg.Result().Cookies(), auth.RefreshCookieName) != nil {
			t.Fatal("change-password should not overwrite qafia_refresh cookie")
		}
		var chgWrap struct {
			Data auth.SessionDTO `json:"data"`
		}
		if err := json.Unmarshal(okChg.Body.Bytes(), &chgWrap); err != nil {
			t.Fatalf("unmarshal change-password: %v", err)
		}
		if chgWrap.Data.AccessToken == "" || chgWrap.Data.AccessToken == sessA.AccessToken {
			t.Fatal("expected fresh accessToken from change-password")
		}

		// Old access JWT sessA invalidated -> 401; fresh access JWT works -> 200.
		assertErrorCode(t, doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.57:1001", nil, sessA.AccessToken, nil, false), http.StatusUnauthorized, platform.CodeUnauthenticated)
		if meFresh := doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.57:1001", nil, chgWrap.Data.AccessToken, nil, false); meFresh.Code != http.StatusOK {
			t.Fatalf("fresh access token /auth/me status = %d, want 200", meFresh.Code)
		}

		// Session B revoked -> 401 TOKEN_REUSE_DETECTED; Session A preserved -> 200!
		assertErrorCode(t, doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.58:1001", nil, "", cookieB, true), http.StatusUnauthorized, platform.CodeTokenReuseDetected)
		if refA := doJSON(http.MethodPost, "/api/v1/auth/refresh", "198.51.100.58:1001", nil, "", cookieA, true); refA.Code != http.StatusOK {
			t.Fatalf("preserved session A refresh status = %d, want 200; body=%s", refA.Code, refA.Body.String())
		}

		// Google-only user calling change-password -> 401 INVALID_CREDENTIALS.
		var gUserID uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'google@example.com'`).Scan(&gUserID); err != nil {
			t.Fatalf("lookup google@example.com: %v", err)
		}
		gTok, err := auth.SignAccessToken(testJWTSecret, gUserID, "user", 1, clock())
		if err != nil {
			t.Fatalf("sign google user token: %v", err)
		}
		gChg := doJSON(http.MethodPost, "/api/v1/auth/change-password", "198.51.100.59:1001", map[string]any{
			"currentPassword": "any-password",
			"newPassword":     "new-valid-passphrase",
		}, gTok, nil, false)
		assertErrorCode(t, gChg, http.StatusUnauthorized, platform.CodeInvalidCredentials)
	})

	t.Run("Google OAuth sign-in, dual-verified E1 linking, and onboarding", func(t *testing.T) {
		// Unconfigured GOOGLE_CLIENT_ID -> 503 SERVICE_UNAVAILABLE.
		unconfSvc := auth.NewService(pool, queries, testJWTSecret, enqueuer, logger)
		if _, errResp := unconfSvc.GoogleAuth(ctx, auth.GoogleAuthInput{IDToken: "tok"}, auth.RequestMetadata{}); errResp == nil || errResp.GetStatus() != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when Google client ID unconfigured, got %+v", errResp)
		}

		// Invalid Google ID token -> 401 UNAUTHENTICATED.
		badTok := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.60:1001", map[string]any{
			"idToken": "bad-google-token",
		}, "", nil, false)
		assertErrorCode(t, badTok, http.StatusUnauthorized, platform.CodeUnauthenticated)

		// Unverified Google email for brand-new user -> 403 EMAIL_NOT_VERIFIED.
		googleVerifier.set("tok-unverified-new", auth.GoogleClaims{
			Subject:       "gsub-unver-new",
			Email:         "unver.google@example.com",
			EmailVerified: false,
			Name:          "Unverified",
			IssuedAt:      clock(),
		})
		unverNew := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.61:1001", map[string]any{
			"idToken": "tok-unverified-new",
		}, "", nil, false)
		assertErrorCode(t, unverNew, http.StatusForbidden, platform.CodeEmailNotVerified)

		// First-time Google signup without onboarding fields -> 422 ONBOARDING_REQUIRED.
		googleVerifier.set("tok-new-1", auth.GoogleClaims{
			Subject:       "gsub-new-1",
			Email:         "New.Google@Example.com",
			EmailVerified: true,
			Name:          strings.Repeat("آ", 70),
			IssuedAt:      clock(),
		})
		missingOnboard := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.62:1001", map[string]any{
			"idToken": "tok-new-1",
		}, "", nil, false)
		assertErrorCode(t, missingOnboard, http.StatusUnprocessableEntity, platform.CodeOnboardingRequired)

		// Duplicate username during onboarding -> 409 USERNAME_TAKEN.
		dupUserOnboard := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.63:1001", map[string]any{
			"idToken":           "tok-new-1",
			"username":          "mir_taqi",
			"primaryLanguage":   "ur",
			"selectedLanguages": []string{"ur", "en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		assertErrorCode(t, dupUserOnboard, http.StatusConflict, platform.CodeUsernameTaken)

		// Valid onboarding -> 200 SessionDTO + qafia_refresh cookie, clamped displayName, password_hash IS NULL, email_verified = true.
		okOnboard := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.64:1001", map[string]any{
			"idToken":           "tok-new-1",
			"username":          "g_poet_new",
			"primaryLanguage":   "ur",
			"selectedLanguages": []string{"ur", "en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if okOnboard.Code != http.StatusOK {
			t.Fatalf("google onboarding status = %d, want 200; body=%s", okOnboard.Code, okOnboard.Body.String())
		}
		if findCookie(okOnboard.Result().Cookies(), auth.RefreshCookieName) == nil {
			t.Fatal("expected qafia_refresh cookie on google onboarding")
		}
		var onboardWrap struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(okOnboard.Body.Bytes(), &onboardWrap)
		if !onboardWrap.Data.User.EmailVerified || len([]rune(onboardWrap.Data.User.DisplayName)) != 60 {
			t.Fatalf("unexpected google onboarded user: %+v", onboardWrap.Data.User)
		}

		// Subsequent sign-in with existing google_sub -> 200 OK (no onboarding fields needed).
		existingSub := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.65:1001", map[string]any{
			"idToken": "tok-new-1",
		}, "", nil, false)
		if existingSub.Code != http.StatusOK {
			t.Fatalf("existing google_sub status = %d, want 200; body=%s", existingSub.Code, existingSub.Body.String())
		}

		// Suspended google_sub user -> 403 ACCOUNT_SUSPENDED.
		setStatus(ctx, t, pool, onboardWrap.Data.User.ID, "suspended")
		suspSub := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.66:1001", map[string]any{
			"idToken": "tok-new-1",
		}, "", nil, false)
		assertErrorCode(t, suspSub, http.StatusForbidden, platform.CodeAccountSuspended)
		setStatus(ctx, t, pool, onboardWrap.Data.User.ID, "active")

		// Dual-verified E1 matrix:
		// (a) Qafia unverified + Google verified -> 409 EMAIL_EXISTS_UNVERIFIED.
		qUnverReg := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.67:1001", map[string]any{
			"email":             "e1.unver@example.com",
			"username":          "e1_unver",
			"displayName":       "E1 Unver",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if qUnverReg.Code != http.StatusCreated {
			t.Fatalf("e1 register status = %d", qUnverReg.Code)
		}
		googleVerifier.set("tok-e1-unver", auth.GoogleClaims{
			Subject:       "gsub-e1-unver",
			Email:         "e1.unver@example.com",
			EmailVerified: true,
			Name:          "E1 Unver",
			IssuedAt:      clock(),
		})
		e1FailQ := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.68:1001", map[string]any{
			"idToken": "tok-e1-unver",
		}, "", nil, false)
		assertErrorCode(t, e1FailQ, http.StatusConflict, platform.CodeEmailExistsUnverified)

		// (b) Qafia verified + Google unverified -> 409 EMAIL_EXISTS_UNVERIFIED.
		if _, err := pool.Exec(ctx, `UPDATE users SET email_verified = TRUE WHERE email = 'e1.unver@example.com'`); err != nil {
			t.Fatalf("verify e1 user: %v", err)
		}
		googleVerifier.set("tok-e1-gunver", auth.GoogleClaims{
			Subject:       "gsub-e1-unver",
			Email:         "e1.unver@example.com",
			EmailVerified: false,
			Name:          "E1 Unver",
			IssuedAt:      clock(),
		})
		e1FailG := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.69:1001", map[string]any{
			"idToken": "tok-e1-gunver",
		}, "", nil, false)
		assertErrorCode(t, e1FailG, http.StatusConflict, platform.CodeEmailExistsUnverified)

		// (c) Both verified -> links google_sub and signs in (200).
		e1LinkOK := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.70:1001", map[string]any{
			"idToken": "tok-e1-unver",
		}, "", nil, false)
		if e1LinkOK.Code != http.StatusOK {
			t.Fatalf("e1 dual-verified link status = %d, want 200; body=%s", e1LinkOK.Code, e1LinkOK.Body.String())
		}
		var linkedSub string
		if err := pool.QueryRow(ctx, `SELECT google_sub FROM users WHERE email = 'e1.unver@example.com'`).Scan(&linkedSub); err != nil || linkedSub != "gsub-e1-unver" {
			t.Fatalf("expected google_sub linked, got %q (err=%v)", linkedSub, err)
		}
	})

	t.Run("step-up hybrid account deletion and Postgres counter/comment invariants", func(t *testing.T) {
		enqueuer.reset()
		// Create user A (victim/target) and user B (to be deleted, password-based) and user C (third commenter).
		regA := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.71:1001", map[string]any{
			"email":             "del.target@example.com",
			"username":          "del_target",
			"displayName":       "Del Target",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		regB := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.72:1001", map[string]any{
			"email":             "del.actor@example.com",
			"username":          "del_actor",
			"displayName":       "Del Actor",
			"password":          "actor-secret-pass",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		regC := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.73:1001", map[string]any{
			"email":             "del.third@example.com",
			"username":          "del_third",
			"displayName":       "Del Third",
			"password":          "my-secret-passphrase",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if regA.Code != http.StatusCreated || regB.Code != http.StatusCreated || regC.Code != http.StatusCreated {
			t.Fatalf("register users for delete test failed: %d %d %d", regA.Code, regB.Code, regC.Code)
		}
		var wrapA, wrapB, wrapC struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(regA.Body.Bytes(), &wrapA)
		_ = json.Unmarshal(regB.Body.Bytes(), &wrapB)
		_ = json.Unmarshal(regC.Body.Bytes(), &wrapC)

		userA := wrapA.Data.User.ID
		userB := wrapB.Data.User.ID
		userC := wrapC.Data.User.ID
		accessB := wrapB.Data.AccessToken

		// Rejects missing / wrong password -> 401 INVALID_CREDENTIALS.
		assertErrorCode(t, doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.74:1001", map[string]any{}, accessB, nil, false), http.StatusUnauthorized, platform.CodeInvalidCredentials)
		assertErrorCode(t, doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.74:1001", map[string]any{"password": "wrong-password"}, accessB, nil, false), http.StatusUnauthorized, platform.CodeInvalidCredentials)

		// Seed social graph, poems, likes, reposts, comments/replies, media_assets, reports, admin_audit_logs.
		poemID := uuid.New()
		commentAWithBReply := uuid.New()
		replyBOnA := uuid.New()
		commentBWithCReply := uuid.New()
		replyCOnB := uuid.New()
		commentBOnlyOwnReply := uuid.New()
		replyBOnOwnB := uuid.New()
		commentBLeaf := uuid.New()
		reportID := uuid.New()
		auditID := uuid.New()

		seedStmts := []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO follows (follower_id, following_id) VALUES ($1, $2), ($3, $1)`, []any{userB, userA, userC}},
			{`UPDATE users SET followers_count = 1, following_count = 1 WHERE id = $1`, []any{userA}},
			{`UPDATE users SET followers_count = 0, following_count = 1 WHERE id = $1`, []any{userC}},
			{
				`INSERT INTO poems (id, author_id, title, content, language, status, published_at, likes_count, comments_count, reposts_count)
				 VALUES ($1, $2, 'Target Poem', 'This is a poem with enough characters.', 'en', 'published', NOW(), 2, 7, 1)`,
				[]any{poemID, userA},
			},
			{`INSERT INTO poem_likes (user_id, poem_id) VALUES ($1, $2), ($3, $2)`, []any{userB, poemID, userC}},
			{`INSERT INTO reposts (id, user_id, poem_id) VALUES ($1, $2, $3)`, []any{uuid.New(), userB, poemID}},
			{
				`INSERT INTO comments (id, poem_id, author_id, parent_id, content, likes_count, replies_count) VALUES
					($1, $4, $3, NULL, 'User A parent', 1, 1),
					($2, $4, $5, $1,   'User B reply on A', 0, 0),
					($6, $4, $5, NULL, 'User B parent with C reply', 0, 1),
					($7, $4, $8, $6,   'User C reply on B', 0, 0),
					($9, $4, $5, NULL, 'User B parent with only own reply', 0, 1),
					($10, $4, $5, $9,  'User B own reply on B', 0, 0),
					($11, $4, $5, NULL, 'User B leaf comment', 0, 0)`,
				[]any{commentAWithBReply, replyBOnA, userA, poemID, userB, commentBWithCReply, replyCOnB, userC, commentBOnlyOwnReply, replyBOnOwnB, commentBLeaf},
			},
			{`INSERT INTO comment_likes (user_id, comment_id) VALUES ($1, $2)`, []any{userB, commentAWithBReply}},
			{
				`INSERT INTO media_assets (id, owner_id, purpose, storage_key, mime_type, size_bytes, status)
				 VALUES ($1, $2, 'avatar', 'avatars/del_actor.webp', 'image/webp', 1024, 'active')`,
				[]any{uuid.New(), userB},
			},
			{
				`INSERT INTO reports (id, reporter_id, target_type, target_id, reason)
				 VALUES ($1, $2, 'poem', $3, 'spam')`,
				[]any{reportID, userB, poemID},
			},
			{
				`INSERT INTO admin_audit_logs (id, admin_id, action, target_type, target_id, report_id, reason)
				 VALUES ($1, $2, 'resolve_report', 'report', $3, $3, 'Resolved test report')`,
				[]any{auditID, userB, reportID},
			},
		}
		for i, stmt := range seedStmts {
			if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
				t.Fatalf("seed delete graph stmt %d: %v", i, err)
			}
		}

		// Delete user B with valid password -> 204 + cleared qafia_refresh cookie.
		delRec := doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.75:1001", map[string]any{
			"password": "actor-secret-pass",
		}, accessB, nil, false)
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("DELETE /users/me status = %d, want 204; body=%s", delRec.Code, delRec.Body.String())
		}
		cleared := findCookie(delRec.Result().Cookies(), auth.RefreshCookieName)
		if cleared == nil || cleared.MaxAge != -1 {
			t.Fatalf("expected cleared qafia_refresh cookie on delete, got %+v", cleared)
		}

		// Subsequent /auth/me returns 401.
		assertErrorCode(t, doJSON(http.MethodGet, "/api/v1/auth/me", "198.51.100.75:1001", nil, accessB, nil, false), http.StatusUnauthorized, platform.CodeUnauthenticated)

		// Verify counters on userA & userC.
		var aFollowers, aFollowing, cFollowing int32
		if err := pool.QueryRow(ctx, `SELECT followers_count, following_count FROM users WHERE id = $1`, userA).Scan(&aFollowers, &aFollowing); err != nil {
			t.Fatalf("query userA counts: %v", err)
		}
		if err := pool.QueryRow(ctx, `SELECT following_count FROM users WHERE id = $1`, userC).Scan(&cFollowing); err != nil {
			t.Fatalf("query userC counts: %v", err)
		}
		if aFollowers != 0 || aFollowing != 1 || cFollowing != 0 {
			t.Fatalf("unexpected user counts after delete: aFollowers=%d aFollowing=%d cFollowing=%d", aFollowers, aFollowing, cFollowing)
		}

		// Verify poem counters: likes_count=1 (only C remains), reposts_count=0, comments_count=3 (commentAWithBReply + anonymized commentBWithCReply + replyCOnB).
		var pLikes, pComments, pReposts int32
		if err := pool.QueryRow(ctx, `SELECT likes_count, comments_count, reposts_count FROM poems WHERE id = $1`, poemID).Scan(&pLikes, &pComments, &pReposts); err != nil {
			t.Fatalf("query poem counts: %v", err)
		}
		if pLikes != 1 || pComments != 3 || pReposts != 0 {
			t.Fatalf("unexpected poem counts: likes=%d comments=%d reposts=%d", pLikes, pComments, pReposts)
		}

		// Verify commentAWithBReply: likes_count=0, replies_count=0.
		var aComLikes, aComReplies int32
		if err := pool.QueryRow(ctx, `SELECT likes_count, replies_count FROM comments WHERE id = $1`, commentAWithBReply).Scan(&aComLikes, &aComReplies); err != nil {
			t.Fatalf("query commentA: %v", err)
		}
		if aComLikes != 0 || aComReplies != 0 {
			t.Fatalf("unexpected commentA counts: likes=%d replies=%d", aComLikes, aComReplies)
		}

		// Verify commentBWithCReply was anonymized.
		var isDeletedAuthor bool
		var anonContent string
		var anonAuthorID *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT author_id, is_deleted_author, content FROM comments WHERE id = $1`, commentBWithCReply).Scan(&anonAuthorID, &isDeletedAuthor, &anonContent); err != nil {
			t.Fatalf("query anonymized comment: %v", err)
		}
		if anonAuthorID != nil || !isDeletedAuthor || anonContent != "[deleted]" {
			t.Fatalf("expected anonymized comment, got author=%v deleted=%v content=%q", anonAuthorID, isDeletedAuthor, anonContent)
		}

		// Verify commentBOnlyOwnReply, replyBOnOwnB, commentBLeaf, replyBOnA were hard-deleted.
		var remCount int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM comments WHERE id = ANY($1::uuid[])`, []uuid.UUID{replyBOnA, commentBOnlyOwnReply, replyBOnOwnB, commentBLeaf}).Scan(&remCount); err != nil {
			t.Fatalf("count deleted comments: %v", err)
		}
		if remCount != 0 {
			t.Fatalf("expected 0 remaining deleted comments, got %d", remCount)
		}

		// Verify reports & admin_audit_logs preserved with NULL reporter_id / admin_id.
		var repReporter, audAdmin *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT reporter_id FROM reports WHERE id = $1`, reportID).Scan(&repReporter); err != nil || repReporter != nil {
			t.Fatalf("expected report preserved with NULL reporter_id, got %v (err=%v)", repReporter, err)
		}
		if err := pool.QueryRow(ctx, `SELECT admin_id FROM admin_audit_logs WHERE id = $1`, auditID).Scan(&audAdmin); err != nil || audAdmin != nil {
			t.Fatalf("expected audit log preserved with NULL admin_id, got %v (err=%v)", audAdmin, err)
		}

		// Verify S3 media keys enqueued.
		if len(enqueuer.mediaKeys) != 1 || len(enqueuer.mediaKeys[0]) != 1 || enqueuer.mediaKeys[0][0] != "avatars/del_actor.webp" {
			t.Fatalf("expected enqueued media delete key avatars/del_actor.webp, got %+v", enqueuer.mediaKeys)
		}

		// Google-only user step-up delete checks: stale iat (401), mismatched sub (401), fresh matching token (204).
		googleVerifier.set("tok-del-g-fresh", auth.GoogleClaims{
			Subject:       "gsub-del-g",
			Email:         "del.google@example.com",
			EmailVerified: true,
			Name:          "Del Google",
			IssuedAt:      clock(),
		})
		gDelReg := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.76:1001", map[string]any{
			"idToken":           "tok-del-g-fresh",
			"username":          "del_google",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if gDelReg.Code != http.StatusOK {
			t.Fatalf("google reg for delete status = %d", gDelReg.Code)
		}
		var gDelWrap struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(gDelReg.Body.Bytes(), &gDelWrap)
		gAccess := gDelWrap.Data.AccessToken

		googleVerifier.set("tok-del-g-stale", auth.GoogleClaims{
			Subject:       "gsub-del-g",
			Email:         "del.google@example.com",
			EmailVerified: true,
			Name:          "Del Google",
			IssuedAt:      clock().Add(-11 * time.Minute),
		})
		assertErrorCode(t, doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.77:1001", map[string]any{
			"googleIdToken": "tok-del-g-stale",
		}, gAccess, nil, false), http.StatusUnauthorized, platform.CodeInvalidCredentials)

		googleVerifier.set("tok-del-g-wrongsub", auth.GoogleClaims{
			Subject:       "gsub-other",
			Email:         "del.google@example.com",
			EmailVerified: true,
			Name:          "Del Google",
			IssuedAt:      clock(),
		})
		assertErrorCode(t, doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.77:1001", map[string]any{
			"googleIdToken": "tok-del-g-wrongsub",
		}, gAccess, nil, false), http.StatusUnauthorized, platform.CodeInvalidCredentials)

		okGDel := doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.77:1001", map[string]any{
			"googleIdToken": "tok-del-g-fresh",
		}, gAccess, nil, false)
		if okGDel.Code != http.StatusNoContent {
			t.Fatalf("google DELETE /users/me status = %d, want 204; body=%s", okGDel.Code, okGDel.Body.String())
		}
	})

	t.Run("F-02 mismatched google_sub on already-linked account rejected 409", func(t *testing.T) {
		googleVerifier.set("tok-f02-orig", auth.GoogleClaims{
			Subject:       "gsub-f02-original",
			Email:         "f02.linked@example.com",
			EmailVerified: true,
			Name:          "Original Poet",
			IssuedAt:      clock(),
		})
		reg := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.81:1001", map[string]any{
			"idToken":           "tok-f02-orig",
			"username":          "f02_poet",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if reg.Code != http.StatusOK {
			t.Fatalf("initial google signup = %d %s, want 200", reg.Code, reg.Body.String())
		}

		// A different Google subject presenting the same verified email must be rejected 409 and must not overwrite google_sub.
		googleVerifier.set("tok-f02-other", auth.GoogleClaims{
			Subject:       "gsub-f02-different",
			Email:         "f02.linked@example.com",
			EmailVerified: true,
			Name:          "Other Account",
			IssuedAt:      clock(),
		})
		conflictRec := doJSON(http.MethodPost, "/api/v1/auth/google", "198.51.100.82:1001", map[string]any{
			"idToken": "tok-f02-other",
		}, "", nil, false)
		if conflictRec.Code != http.StatusConflict {
			t.Fatalf("mismatched google_sub status = %d %s, want 409", conflictRec.Code, conflictRec.Body.String())
		}

		var storedSub string
		if err := pool.QueryRow(ctx, `SELECT google_sub FROM users WHERE email = 'f02.linked@example.com'`).Scan(&storedSub); err != nil {
			t.Fatalf("query stored google_sub: %v", err)
		}
		if storedSub != "gsub-f02-original" {
			t.Fatalf("stored google_sub = %q, want gsub-f02-original", storedSub)
		}
	})

	t.Run("F-03 DeleteMe decrements other users collection poems_count", func(t *testing.T) {
		regCurator := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.83:1001", map[string]any{
			"email":             "f03.curator@example.com",
			"username":          "f03_curator",
			"displayName":       "Curator",
			"password":          "curator-pass-123",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		regAuthor := doJSON(http.MethodPost, "/api/v1/auth/register", "198.51.100.84:1001", map[string]any{
			"email":             "f03.author@example.com",
			"username":          "f03_author",
			"displayName":       "Author",
			"password":          "author-pass-123",
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		}, "", nil, false)
		if regCurator.Code != http.StatusCreated || regAuthor.Code != http.StatusCreated {
			t.Fatalf("register f03 users failed: %d %d", regCurator.Code, regAuthor.Code)
		}
		var wCurator, wAuthor struct {
			Data auth.SessionDTO `json:"data"`
		}
		_ = json.Unmarshal(regCurator.Body.Bytes(), &wCurator)
		_ = json.Unmarshal(regAuthor.Body.Bytes(), &wAuthor)

		colID := uuid.New()
		curatorPoemID := uuid.New()
		authorPoem1 := uuid.New()
		authorPoem2 := uuid.New()
		stmts := []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO collections (id, owner_id, name, is_public, poems_count) VALUES ($1, $2, 'Mixed Chapbook', TRUE, 3)`, []any{colID, wCurator.Data.User.ID}},
			{`INSERT INTO poems (id, author_id, title, content, language, status, published_at) VALUES ($1, $2, 'Curator Poem', 'Curator lines stay intact here.', 'en', 'published', NOW())`, []any{curatorPoemID, wCurator.Data.User.ID}},
			{`INSERT INTO poems (id, author_id, title, content, language, status, published_at) VALUES ($1, $2, 'Author Poem 1', 'First poem by deleted author.', 'en', 'published', NOW())`, []any{authorPoem1, wAuthor.Data.User.ID}},
			{`INSERT INTO poems (id, author_id, title, content, language, status, published_at) VALUES ($1, $2, 'Author Poem 2', 'Second poem by deleted author.', 'en', 'published', NOW())`, []any{authorPoem2, wAuthor.Data.User.ID}},
			{`INSERT INTO collection_poems (collection_id, poem_id) VALUES ($1, $2), ($1, $3), ($1, $4)`, []any{colID, curatorPoemID, authorPoem1, authorPoem2}},
		}
		for i, stmt := range stmts {
			if _, err := pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
				t.Fatalf("seed f03 stmt %d: %v", i, err)
			}
		}

		delRec := doJSON(http.MethodDelete, "/api/v1/users/me", "198.51.100.85:1001", map[string]any{
			"password": "author-pass-123",
		}, wAuthor.Data.AccessToken, nil, false)
		if delRec.Code != http.StatusNoContent {
			t.Fatalf("DELETE /users/me = %d %s, want 204", delRec.Code, delRec.Body.String())
		}

		var poemsCount, actualRows int
		if err := pool.QueryRow(ctx, `SELECT poems_count FROM collections WHERE id = $1`, colID).Scan(&poemsCount); err != nil {
			t.Fatalf("query collection poems_count: %v", err)
		}
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM collection_poems WHERE collection_id = $1`, colID).Scan(&actualRows); err != nil {
			t.Fatalf("count collection_poems: %v", err)
		}
		if poemsCount != 1 || actualRows != 1 {
			t.Fatalf("after DeleteMe: poems_count=%d actualRows=%d, want 1 and 1", poemsCount, actualRows)
		}
	})

	t.Run("F-01 refresh vs password-reset race leaves zero active sessions", func(t *testing.T) {
		for iter := 0; iter < 6; iter++ {
			email := fmt.Sprintf("f01.race.%d@example.com", iter)
			username := fmt.Sprintf("f01_race_%d", iter)
			res, errResp := svc.Register(ctx, auth.RegisterInput{
				Email:             email,
				Username:          username,
				DisplayName:       "Race Poet",
				Password:          "initial-pass-123",
				PrimaryLanguage:   "en",
				SelectedLanguages: []string{"en"},
				AgeConfirmed:      true,
				TermsAccepted:     true,
			}, auth.RequestMetadata{ClientIP: "198.51.100.90", UserAgent: "race-test"})
			if errResp != nil {
				t.Fatalf("iter %d register: %v", iter, errResp)
			}

			enqueuer.reset()
			if _, errResp := svc.ForgotPassword(ctx, email); errResp != nil {
				t.Fatalf("iter %d forgot-password: %v", iter, errResp)
			}
			enqueuer.mu.Lock()
			if len(enqueuer.resetEmails) != 1 {
				enqueuer.mu.Unlock()
				t.Fatalf("iter %d expected 1 reset email, got %d", iter, len(enqueuer.resetEmails))
			}
			resetToken := enqueuer.resetEmails[0].Token
			enqueuer.mu.Unlock()

			start := make(chan struct{})
			var wg sync.WaitGroup
			var refRes auth.Result
			var refErr, resetErr *platform.ErrorResponse

			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				refRes, _, refErr = svc.Refresh(ctx, res.RefreshToken, auth.RequestMetadata{ClientIP: "198.51.100.91", UserAgent: "race-refresh"})
			}()
			go func() {
				defer wg.Done()
				<-start
				_, resetErr = svc.ResetPassword(ctx, resetToken, "reset-pass-456")
			}()
			close(start)
			wg.Wait()

			if resetErr != nil {
				t.Fatalf("iter %d ResetPassword failed: status=%d code=%s msg=%s", iter, resetErr.GetStatus(), resetErr.ErrorBody.Code, resetErr.ErrorBody.Message)
			}
			if refErr != nil && refErr.GetStatus() >= 500 {
				t.Fatalf("iter %d Refresh returned 5xx: %v", iter, refErr)
			}

			var activeRefreshCount int
			if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL`, res.Session.User.ID).Scan(&activeRefreshCount); err != nil {
				t.Fatalf("iter %d count active refresh tokens: %v", iter, err)
			}
			if activeRefreshCount != 0 {
				t.Fatalf("iter %d expected 0 active refresh tokens after password reset race, got %d", iter, activeRefreshCount)
			}

			if refErr == nil {
				// If Refresh won first, ResetPassword must have revoked the rotated refresh token and invalidated the minted JWT.
				if _, _, afterErr := svc.Refresh(ctx, refRes.RefreshToken, auth.RequestMetadata{}); afterErr == nil || afterErr.GetStatus() != http.StatusUnauthorized {
					t.Fatalf("iter %d rotated refresh token survived password reset: err=%v", iter, afterErr)
				}
				if _, authErr := svc.AuthenticateAccessToken(ctx, refRes.Session.AccessToken); authErr == nil || authErr.GetStatus() != http.StatusUnauthorized {
					t.Fatalf("iter %d minted access token survived password reset: err=%v", iter, authErr)
				}
			}
		}
	})

	t.Run("new auth endpoints enforce IP rate limit", func(t *testing.T) {
		ip := "203.0.113.88:9000"
		for i := 0; i < 10; i++ {
			rec := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", ip, map[string]any{
				"email": "nobody@example.com",
			}, "", nil, false)
			if rec.Code != http.StatusOK {
				t.Fatalf("forgot-password %d status = %d, want 200", i+1, rec.Code)
			}
		}
		limited := doJSON(http.MethodPost, "/api/v1/auth/forgot-password", ip, map[string]any{
			"email": "nobody@example.com",
		}, "", nil, false)
		assertErrorCode(t, limited, http.StatusTooManyRequests, platform.CodeRateLimited)
		if limited.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429")
		}
	})

	t.Run("auth endpoint rate limiting and Redis outage behavior", func(t *testing.T) {
		ip := "203.0.113.99:9000"
		for i := 0; i < 10; i++ {
			rec := doJSON(http.MethodPost, "/api/v1/auth/login", ip, map[string]any{
				"email":    "nobody@example.com",
				"password": "wrong-password",
			}, "", nil, false)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("login %d status = %d, want 401", i+1, rec.Code)
			}
		}

		limited := doJSON(http.MethodPost, "/api/v1/auth/login", ip, map[string]any{
			"email":    "nobody@example.com",
			"password": "wrong-password",
		}, "", nil, false)
		assertErrorCode(t, limited, http.StatusTooManyRequests, platform.CodeRateLimited)
		if limited.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429")
		}

		// Simulate Redis failure -> auth fails closed (503), /languages fails open (200).
		if err := redisClient.Close(); err != nil {
			t.Fatalf("close redis client: %v", err)
		}
		outageAuth := doJSON(http.MethodPost, "/api/v1/auth/login", "203.0.113.100:9000", map[string]any{
			"email":    "nobody@example.com",
			"password": "wrong-password",
		}, "", nil, false)
		assertErrorCode(t, outageAuth, http.StatusServiceUnavailable, platform.CodeServiceUnavailable)

		outageLangs := doJSON(http.MethodGet, "/api/v1/languages", "203.0.113.100:9000", nil, "", nil, false)
		if outageLangs.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/languages during Redis outage status = %d, want 200; body=%s", outageLangs.Code, outageLangs.Body.String())
		}
	})
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func setStatus(ctx context.Context, t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, status string) {
	t.Helper()
	if _, err := pool.Exec(ctx, "UPDATE users SET status = $2 WHERE id = $1", userID, status); err != nil {
		t.Fatalf("set user status %s: %v", status, err)
	}
}

func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	var env platform.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v; body=%s", err, rec.Body.String())
	}
	if env.ErrorBody.Code != wantCode {
		t.Fatalf("error code = %q, want %q; body=%s", env.ErrorBody.Code, wantCode, rec.Body.String())
	}
	if env.ErrorBody.RequestID == "" {
		t.Fatalf("expected non-empty requestId in error envelope: %s", rec.Body.String())
	}
}

type enqueuedEmail struct {
	UserID uuid.UUID
	Email  string
	Token  string
}

type fakeTaskEnqueuer struct {
	mu           sync.Mutex
	verifyEmails []enqueuedEmail
	resetEmails  []enqueuedEmail
	mediaKeys    [][]string
	err          error
}

func (f *fakeTaskEnqueuer) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verifyEmails = nil
	f.resetEmails = nil
	f.mediaKeys = nil
	f.err = nil
}

func (f *fakeTaskEnqueuer) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeTaskEnqueuer) EnqueueVerificationEmail(_ context.Context, userID uuid.UUID, email, rawToken string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.verifyEmails = append(f.verifyEmails, enqueuedEmail{UserID: userID, Email: email, Token: rawToken})
	return nil
}

func (f *fakeTaskEnqueuer) EnqueuePasswordResetEmail(_ context.Context, userID uuid.UUID, email, rawToken string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.resetEmails = append(f.resetEmails, enqueuedEmail{UserID: userID, Email: email, Token: rawToken})
	return nil
}

func (f *fakeTaskEnqueuer) EnqueueMediaDeleteKeys(_ context.Context, keys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.mediaKeys = append(f.mediaKeys, append([]string(nil), keys...))
	return nil
}

func (f *fakeTaskEnqueuer) EnqueueAIAnalysis(_ context.Context, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeTaskEnqueuer) EnqueueAIGenerate(_ context.Context, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

type fakeGoogleVerifier struct {
	mu     sync.Mutex
	tokens map[string]auth.GoogleClaims
}

func (f *fakeGoogleVerifier) set(idToken string, claims auth.GoogleClaims) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[idToken] = claims
}

func (f *fakeGoogleVerifier) VerifyIDToken(_ context.Context, idToken, _ string) (auth.GoogleClaims, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	claims, ok := f.tokens[idToken]
	if !ok {
		return auth.GoogleClaims{}, errors.New("invalid google id token")
	}
	return claims, nil
}

func TestBuildRefreshCookiesSameSite(t *testing.T) {
	t.Run("defaults zero SameSite to Lax", func(t *testing.T) {
		set := auth.BuildRefreshCookie("tok-1", false, 0)
		if !strings.Contains(set, "HttpOnly") || !strings.Contains(set, "SameSite=Lax") || strings.Contains(set, "Secure") {
			t.Fatalf("unexpected set cookie: %q", set)
		}
		cleared := auth.BuildClearRefreshCookie(false, 0)
		if !strings.Contains(cleared, "Max-Age=0") || !strings.Contains(cleared, "SameSite=Lax") {
			t.Fatalf("unexpected clear cookie: %q", cleared)
		}
	})

	t.Run("supports SameSite=None with Secure", func(t *testing.T) {
		set := auth.BuildRefreshCookie("tok-2", true, http.SameSiteNoneMode)
		if !strings.Contains(set, "HttpOnly") || !strings.Contains(set, "Secure") || !strings.Contains(set, "SameSite=None") {
			t.Fatalf("unexpected cross-site set cookie: %q", set)
		}
		cleared := auth.BuildClearRefreshCookie(true, http.SameSiteNoneMode)
		if !strings.Contains(cleared, "Max-Age=0") || !strings.Contains(cleared, "Secure") || !strings.Contains(cleared, "SameSite=None") {
			t.Fatalf("unexpected cross-site clear cookie: %q", cleared)
		}
	})
}
