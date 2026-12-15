package auth_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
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
	svc := auth.NewService(pool, queries, testJWTSecret, nil, logger)

	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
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
