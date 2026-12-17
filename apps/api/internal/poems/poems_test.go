package poems_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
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
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-poems-test"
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

func TestCursorHelpers(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 30, 45, 123456789, time.UTC)
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}

	encoded := poems.EncodeCursor(now, id)
	decoded, errResp := poems.DecodeCursor(encoded)
	if errResp != nil {
		t.Fatalf("DecodeCursor failed: %+v", errResp)
	}
	if decoded == nil || !decoded.Timestamp.Equal(now) || decoded.ID != id {
		t.Fatalf("DecodeCursor = %+v, want (%v, %s)", decoded, now, id)
	}

	if got, errResp := poems.DecodeCursor("   "); errResp != nil || got != nil {
		t.Fatalf("empty cursor = (%+v, %+v), want (nil, nil)", got, errResp)
	}

	for _, bad := range []string{"!!!not-base64!!!", "e30", "eyJ0cyI6ImJhZCIsImlkIjoiYmFkIn0"} {
		if _, errResp := poems.DecodeCursor(bad); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Errorf("DecodeCursor(%q) = %+v, want 400 BAD_REQUEST", bad, errResp)
		}
	}

	for _, badLimit := range []int{-1, 0, 51, 500} {
		if _, errResp := poems.ValidatePageLimit(badLimit); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
			t.Errorf("ValidatePageLimit(%d) = %+v, want 422", badLimit, errResp)
		}
	}
	for _, okLimit := range []int{1, 20, 50} {
		got, errResp := poems.ValidatePageLimit(okLimit)
		if errResp != nil || int(got) != okLimit {
			t.Errorf("ValidatePageLimit(%d) = (%d, %+v), want (%d, nil)", okLimit, got, errResp, okLimit)
		}
	}
}

func TestPoemValidationHelpers(t *testing.T) {
	t.Run("content preserves stanzas and normalizes CRLF and NFC", func(t *testing.T) {
		raw := "  Line one\r\nLine two\r\n\r\nStanza two e\u0301"
		got := poems.NormalizePoemContent(raw)
		want := "  Line one\nLine two\n\nStanza two é"
		if got != want {
			t.Fatalf("NormalizePoemContent = %q, want %q", got, want)
		}
	})

	t.Run("hashtags normalize dedupe and enforce limits", func(t *testing.T) {
		tags, errMsg := poems.ValidateHashtags([]string{"#Akşam", "  akşam ", "#Şiir", "ghazal"})
		if errMsg != "" {
			t.Fatalf("unexpected hashtag error: %s", errMsg)
		}
		if len(tags) != 3 {
			t.Fatalf("len(tags) = %d, want 3 (%+v)", len(tags), tags)
		}
		if tags[0].DisplayTag != "akşam" || tags[1].DisplayTag != "şiir" || tags[2].DisplayTag != "ghazal" {
			t.Fatalf("unexpected tags: %+v", tags)
		}

		for _, tc := range []struct {
			name string
			in   []string
		}{
			{"too many", []string{"a", "b", "c", "d", "e", "f"}},
			{"empty after hash", []string{"###"}},
			{"internal space", []string{"good tag"}},
			{"internal hash", []string{"good#tag"}},
			{"over 30 runes", []string{strings.Repeat("ش", 31)}},
		} {
			if _, msg := poems.ValidateHashtags(tc.in); msg == "" {
				t.Errorf("%s: expected validation error", tc.name)
			}
		}
	})

	t.Run("create input boundaries and primary-secondary exclusion", func(t *testing.T) {
		okContent := "Roses are red\nViolets are blue\n\nAnd poetry stays true."
		clean, fields := poems.ValidateCreateInput(poems.CreatePoemInput{
			Title:              "  " + strings.Repeat("ق", 120) + "  ",
			Content:            okContent,
			Language:           " TR ",
			SecondaryLanguages: []string{"en", "EN", "ur"},
			Hashtags:           []string{"#Konya"},
			Publish:            true,
		})
		if len(fields) > 0 {
			t.Fatalf("expected valid input, got fields=%+v", fields)
		}
		if clean.Language != "tr" || !slices.Equal(clean.SecondaryLanguages, []string{"en", "ur"}) {
			t.Fatalf("unexpected normalized languages: %+v", clean)
		}

		for _, tc := range []struct {
			name      string
			in        poems.CreatePoemInput
			wantField string
		}{
			{"empty title", poems.CreatePoemInput{Title: "   ", Content: okContent, Language: "en"}, "title"},
			{"121-rune title", poems.CreatePoemInput{Title: strings.Repeat("a", 121), Content: okContent, Language: "en"}, "title"},
			{"short content", poems.CreatePoemInput{Title: "T", Content: "short", Language: "en"}, "content"},
			{"whitespace-only content", poems.CreatePoemInput{Title: "T", Content: strings.Repeat(" ", 20), Language: "en"}, "content"},
			{"over 15000 runes", poems.CreatePoemInput{Title: "T", Content: strings.Repeat("a", 15001), Language: "en"}, "content"},
			{"primary in secondary", poems.CreatePoemInput{Title: "T", Content: okContent, Language: "en", SecondaryLanguages: []string{"en"}}, "secondaryLanguages"},
			{"3 secondary", poems.CreatePoemInput{Title: "T", Content: okContent, Language: "en", SecondaryLanguages: []string{"ur", "tr", "bn"}}, "secondaryLanguages"},
		} {
			_, got := poems.ValidateCreateInput(tc.in)
			if len(got[tc.wantField]) == 0 {
				t.Errorf("%s: expected error on %q, got %+v", tc.name, tc.wantField, got)
			}
		}
	})

	t.Run("search text folds Turkish and Arabic/Urdu tokens", func(t *testing.T) {
		tags := []poems.NormalizedHashtag{{NormalizedTag: "akşam", DisplayTag: "akşam"}}
		s := poems.BuildSearchText("tr", "İstanbul", "Akşam güneş batar\nŞiir başlar", tags)
		if !strings.Contains(s, "istanbul") || !strings.Contains(s, "aksam") || !strings.Contains(s, "gunes") {
			t.Fatalf("unexpected Turkish search_text: %q", s)
		}
	})
}

func TestPreviewProsodyStateless(t *testing.T) {
	svc := poems.NewService(nil, nil, nil, "", nil)

	cases := []struct {
		name       string
		language   string
		content    string
		wantLang   string
		wantSystem string
	}{
		{
			name:       "english",
			language:   "en",
			content:    "The quiet light fades softly on the hill\nThe evening air is gentle, calm, and still",
			wantLang:   "en",
			wantSystem: "syllable_rhyme",
		},
		{
			name:       "urdu",
			language:   "ur",
			content:    "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے\n\nچاند کھلا ہے آنگن میں\nدرد کا گیت سحر میں ہے",
			wantLang:   "ur",
			wantSystem: "radif_qafia",
		},
		{
			name:       "turkish",
			language:   "tr",
			content:    "Akşam oldu gökyüzü kızıla boyandı\nGönlümdeki sızı sessizce uyandı",
			wantLang:   "tr",
			wantSystem: "hece",
		},
		{
			name:       "bengali",
			language:   "bn",
			content:    "আকাশের নিচে নদীর ধারে আলো\nসন্ধ্যার বাতাসে মনটা লাগে ভালো",
			wantLang:   "bn",
			wantSystem: "matra",
		},
		{
			name:       "arabic",
			language:   "ar",
			content:    "في سكون الليل يغني القمر\nعلى ضفاف النهر يسري السهر",
			wantLang:   "ar",
			wantSystem: "qafiya_rawi",
		},
		{
			name:       "auto-detect empty language",
			language:   "",
			content:    "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے",
			wantLang:   "ur",
			wantSystem: "radif_qafia",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, errResp := svc.PreviewProsody(poems.PreviewProsodyInput{
				Language: tc.language,
				Content:  tc.content,
			})
			if errResp != nil {
				t.Fatalf("unexpected error: %+v", errResp)
			}
			if res.Language != tc.wantLang {
				t.Fatalf("Language = %q, want %q", res.Language, tc.wantLang)
			}
			if res.Meter.System != tc.wantSystem {
				t.Fatalf("Meter.System = %q, want %q", res.Meter.System, tc.wantSystem)
			}
			if tc.language == "ar" && (res.RhymeScheme != "AA" || res.Rawi != "ر") {
				t.Fatalf("arabic prosody = (%q, %q), want (AA, ر)", res.RhymeScheme, res.Rawi)
			}
			if res.LineCount < 2 {
				t.Fatalf("LineCount = %d, want >= 2", res.LineCount)
			}
		})
	}

	if _, errResp := svc.PreviewProsody(poems.PreviewProsodyInput{
		Language: "fr",
		Content:  "Bonjour monde",
	}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
		t.Fatalf("invalid language = %+v, want 422", errResp)
	}

	if _, errResp := svc.PreviewProsody(poems.PreviewProsodyInput{
		Language: "en",
		Content:  strings.Repeat("a", 15001),
	}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
		t.Fatalf("over-limit content = %+v, want 422", errResp)
	}
}

func TestPoemsLifecycleIntegration(t *testing.T) {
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
	rateLimiter := platform.NewRateLimiter(redisClient, logger)

	currentNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		defer clockMu.Unlock()
		currentNow = currentNow.Add(d)
	}

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	authSvc.WithClock(nowFn)
	authSvc.WithMediaPublicBaseURL(testS3PublicBaseURL)

	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	poemsSvc.WithClock(nowFn)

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
		req.RemoteAddr = "203.0.113.10:12345"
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

	// Helper: seed user directly in DB and mint an access token via auth.Service.Login.
	type testUser struct {
		ID       uuid.UUID
		Username string
		Email    string
		Token    string
	}
	createUser := func(username string, verified bool, primaryLang string, selectedLangs []string) testUser {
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
			) VALUES ($1, $2, $3, $4, $5, 'user', 'active', $6, $7, $7, 'en', $8, $9)
		`, id, email, username, strings.ToUpper(username[:1])+username[1:], hash, verified, now, primaryLang, selectedLangs)
		if err != nil {
			t.Fatalf("insert user %s: %v", username, err)
		}
		sess, errResp := authSvc.Login(ctx, auth.LoginInput{
			Email:    email,
			Password: "super-secret-passphrase",
		}, auth.RequestMetadata{
			ClientIP:  "203.0.113.10",
			UserAgent: "poems-test",
		})
		if errResp != nil {
			t.Fatalf("login %s failed: %+v", username, errResp)
		}
		return testUser{ID: id, Username: username, Email: email, Token: sess.Session.AccessToken}
	}

	getPoemsCount := func(userID uuid.UUID) int32 {
		t.Helper()
		var cnt int32
		if err := pool.QueryRow(ctx, `SELECT poems_count FROM users WHERE id = $1`, userID).Scan(&cnt); err != nil {
			t.Fatalf("query poems_count: %v", err)
		}
		return cnt
	}

	getSelectedLanguages := func(userID uuid.UUID) []string {
		t.Helper()
		var langs []string
		if err := pool.QueryRow(ctx, `SELECT selected_languages FROM users WHERE id = $1`, userID).Scan(&langs); err != nil {
			t.Fatalf("query selected_languages: %v", err)
		}
		return langs
	}

	unverifiedUser := createUser("unverified_poet", false, "en", []string{"en"})
	alice := createUser("alice_poet", true, "en", []string{"en"})
	bob := createUser("bob_poet", true, "ur", []string{"ur", "en"})

	t.Run("detect-language across all 5 scripts and validation", func(t *testing.T) {
		rrUnauth := doReq(http.MethodPost, "/api/v1/poems/detect-language", "", map[string]string{"text": "Hello world"})
		if rrUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("unauth detect-language = %d, want 401", rrUnauth.Code)
		}

		cases := []struct {
			name     string
			text     string
			wantLang string
			wantDir  string
		}{
			{"english", "The autumn leaves drift softly down the quiet lane", "en", "ltr"},
			{"urdu", "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے", "ur", "rtl"},
			{"turkish", "Akşam rüzgarı eser gönlümde sessizce ışıkla", "tr", "ltr"},
			{"bengali", "আকাশের নিচে নদীর ধারে সন্ধ্যার আলো", "bn", "ltr"},
			{"arabic", "في سكون الليل يغني القمر على الساحل", "ar", "rtl"},
			{"empty", "   ", "en", "ltr"},
		}

		for _, tc := range cases {
			rr := doReq(http.MethodPost, "/api/v1/poems/detect-language", alice.Token, map[string]string{"text": tc.text})
			if rr.Code != http.StatusOK {
				t.Fatalf("%s: status = %d, body=%s", tc.name, rr.Code, rr.Body.String())
			}
			var resp struct {
				Data poems.DetectLanguageDTO `json:"data"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode detect-language: %v", err)
			}
			if resp.Data.Language != tc.wantLang || resp.Data.Direction != tc.wantDir {
				t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, resp.Data.Language, resp.Data.Direction, tc.wantLang, tc.wantDir)
			}
		}

		rrTooLong := doReq(http.MethodPost, "/api/v1/poems/detect-language", alice.Token, map[string]string{
			"text": strings.Repeat("a", 15001),
		})
		if rrTooLong.Code != http.StatusUnprocessableEntity {
			t.Fatalf("over-limit detect-language = %d, want 422", rrTooLong.Code)
		}
	})

	t.Run("preview-prosody HTTP auth, validation, and 5-language analysis", func(t *testing.T) {
		rrUnauth := doReq(http.MethodPost, "/api/v1/poems/preview-prosody", "", map[string]string{
			"language": "en",
			"content":  "Soft rain falls on stone\nEvening lingers on alone",
		})
		if rrUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("unauth preview-prosody = %d, want 401", rrUnauth.Code)
		}

		cases := []struct {
			name       string
			language   string
			content    string
			wantLang   string
			wantSystem string
		}{
			{"en", "en", "Soft rain falls on stone\nEvening lingers on alone", "en", "syllable_rhyme"},
			{"ur", "ur", "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے", "ur", "radif_qafia"},
			{"tr", "tr", "Akşam oldu gökyüzü kızıla boyandı\nGönlümdeki sızı sessizce uyandı", "tr", "hece"},
			{"bn", "bn", "আকাশের নিচে নদীর ধারে আলো\nসন্ধ্যার বাতাসে মনটা লাগে ভালো", "bn", "matra"},
			{"ar", "ar", "في سكون الليل يغني القمر\nعلى ضفاف النهر يسري السهر", "ar", "qafiya_rawi"},
			{"auto", "", "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے", "ur", "radif_qafia"},
		}
		for _, tc := range cases {
			rr := doReq(http.MethodPost, "/api/v1/poems/preview-prosody", alice.Token, map[string]string{
				"language": tc.language,
				"content":  tc.content,
			})
			if rr.Code != http.StatusOK {
				t.Fatalf("%s: status = %d, body=%s", tc.name, rr.Code, rr.Body.String())
			}
			var resp struct {
				Data prosody.Result `json:"data"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode preview-prosody: %v", err)
			}
			if resp.Data.Language != tc.wantLang || resp.Data.Meter.System != tc.wantSystem {
				t.Fatalf("%s: got (%q, %q), want (%q, %q)", tc.name, resp.Data.Language, resp.Data.Meter.System, tc.wantLang, tc.wantSystem)
			}
			if tc.name == "ar" && (resp.Data.RhymeScheme != "AA" || resp.Data.Rawi != "ر") {
				t.Fatalf("ar preview-prosody got (%q, %q), want (AA, ر)", resp.Data.RhymeScheme, resp.Data.Rawi)
			}
		}

		rrBadLang := doReq(http.MethodPost, "/api/v1/poems/preview-prosody", alice.Token, map[string]string{
			"language": "fr",
			"content":  "Bonjour tout le monde",
		})
		if rrBadLang.Code != http.StatusUnprocessableEntity {
			t.Fatalf("bad language preview-prosody = %d, want 422", rrBadLang.Code)
		}

		rrLong := doReq(http.MethodPost, "/api/v1/poems/preview-prosody", alice.Token, map[string]string{
			"language": "en",
			"content":  strings.Repeat("a", 15001),
		})
		if rrLong.Code != http.StatusUnprocessableEntity {
			t.Fatalf("over-limit preview-prosody = %d, want 422", rrLong.Code)
		}
	})

	t.Run("unverified user draft vs publish gate", func(t *testing.T) {
		draftBody := map[string]any{
			"title":    "Quiet Draft",
			"content":  "Soft rain falls on the stone\nWhile twilight lingers on",
			"language": "en",
			"hashtags": []string{"#Rain", "Evening"},
			"publish":  false,
		}
		rr := doReq(http.MethodPost, "/api/v1/poems", unverifiedUser.Token, draftBody)
		if rr.Code != http.StatusCreated {
			t.Fatalf("unverified draft create = %d, body=%s", rr.Code, rr.Body.String())
		}
		var created struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
			t.Fatalf("decode created draft: %v", err)
		}
		if created.Data.Status != "draft" || created.Data.PublishedAt != nil || created.Data.ProsodyResult == nil {
			t.Fatalf("unexpected draft response: %+v", created.Data)
		}
		if !slices.Equal(created.Data.Hashtags, []string{"evening", "rain"}) {
			t.Fatalf("hashtags = %+v, want [evening rain]", created.Data.Hashtags)
		}
		if got := getPoemsCount(unverifiedUser.ID); got != 0 {
			t.Fatalf("poems_count after draft = %d, want 0", got)
		}

		// Direct publish blocked for unverified user.
		draftBody["publish"] = true
		rrPub := doReq(http.MethodPost, "/api/v1/poems", unverifiedUser.Token, draftBody)
		if rrPub.Code != http.StatusForbidden || !strings.Contains(rrPub.Body.String(), platform.CodeEmailNotVerified) {
			t.Fatalf("unverified direct publish = %d %s, want 403 EMAIL_NOT_VERIFIED", rrPub.Code, rrPub.Body.String())
		}

		// Explicit /publish blocked for unverified user.
		rrPub2 := doReq(http.MethodPost, "/api/v1/poems/"+created.Data.ID.String()+"/publish", unverifiedUser.Token, nil)
		if rrPub2.Code != http.StatusForbidden || !strings.Contains(rrPub2.Body.String(), platform.CodeEmailNotVerified) {
			t.Fatalf("unverified /publish = %d %s, want 403 EMAIL_NOT_VERIFIED", rrPub2.Code, rrPub2.Body.String())
		}
	})

	var alicePublishedID uuid.UUID
	var aliceDraftID uuid.UUID

	t.Run("direct publish auto-adds language, updates prosody and search_text", func(t *testing.T) {
		trPoem := "Akşam olur karanlık basar\nYıldızlar gökte parlar\n\nGönül yine seni arar\nRüzgar sessizce ağlar"
		rr := doReq(http.MethodPost, "/api/v1/poems", alice.Token, map[string]any{
			"title":              "Konya Akşamı",
			"content":            trPoem,
			"language":           "tr",
			"secondaryLanguages": []string{"en"},
			"hashtags":           []string{"#Akşam", "şiir", "#akşam"},
			"publish":            true,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("direct publish = %d, body=%s", rr.Code, rr.Body.String())
		}
		var resp struct {
			Data poems.PoemDTO         `json:"data"`
			Meta *poems.PublishMetaDTO `json:"meta"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode publish resp: %v", err)
		}
		alicePublishedID = resp.Data.ID

		if resp.Data.Status != "published" || resp.Data.PublishedAt == nil {
			t.Fatalf("expected published poem with publishedAt, got %+v", resp.Data)
		}
		if resp.Meta == nil || resp.Meta.AddedLanguage != "tr" {
			t.Fatalf("expected meta.addedLanguage=tr, got %+v", resp.Meta)
		}
		if resp.Data.ProsodyResult == nil || resp.Data.ProsodyResult.Meter.System != "hece" {
			t.Fatalf("expected Turkish hece prosody result, got %+v", resp.Data.ProsodyResult)
		}
		if !slices.Equal(resp.Data.Hashtags, []string{"akşam", "şiir"}) {
			t.Fatalf("hashtags = %+v, want [akşam şiir]", resp.Data.Hashtags)
		}
		if got := getPoemsCount(alice.ID); got != 1 {
			t.Fatalf("alice poems_count = %d, want 1", got)
		}
		if langs := getSelectedLanguages(alice.ID); !slices.Contains(langs, "tr") {
			t.Fatalf("alice selected_languages = %+v, expected tr auto-added", langs)
		}

		// Verify search_text normalized in DB.
		var searchText string
		if err := pool.QueryRow(ctx, `SELECT search_text FROM poems WHERE id = $1`, alicePublishedID).Scan(&searchText); err != nil {
			t.Fatalf("query search_text: %v", err)
		}
		if !strings.Contains(searchText, "aksam") || !strings.Contains(searchText, "siir") {
			t.Fatalf("expected Turkish ASCII-folded tokens in search_text, got %q", searchText)
		}

		// Create a private draft for alice as well.
		rrDraft := doReq(http.MethodPost, "/api/v1/poems", alice.Token, map[string]any{
			"title":    "Private Note",
			"content":  "Unfinished stanza in the rain\nWaiting for dawn again",
			"language": "en",
			"publish":  false,
		})
		if rrDraft.Code != http.StatusCreated {
			t.Fatalf("alice draft = %d, body=%s", rrDraft.Code, rrDraft.Body.String())
		}
		var dResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rrDraft.Body.Bytes(), &dResp); err != nil {
			t.Fatalf("decode alice draft: %v", err)
		}
		aliceDraftID = dResp.Data.ID
	})

	t.Run("visibility, AI analysis hydration, IDOR, blocks, hidden and suspended", func(t *testing.T) {
		// Seed a cached poem_ai_analyses row on alicePublishedID.
		jobID, _ := uuid.NewV7()
		_, err := pool.Exec(ctx, `
			INSERT INTO ai_jobs (id, user_id, poem_id, job_type, status, request_payload, model)
			VALUES ($1, $2, $3, 'analysis', 'completed', '{}'::jsonb, 'gemini-2.5-flash')
		`, jobID, alice.ID, alicePublishedID)
		if err != nil {
			t.Fatalf("seed ai_job: %v", err)
		}
		_, err = pool.Exec(ctx, `
			INSERT INTO poem_ai_analyses (poem_id, job_id, result, is_stale, analyzed_at)
			VALUES ($1, $2, $3::jsonb, FALSE, $4)
		`, alicePublishedID, jobID, `{"form":"Hece lyric","style":"Pastoral","themes":["evening","longing"],"rhymeScheme":"AAAA","meter":"11-syllable hece","stanzaPattern":"2 couplets","insights":"Clean nocturnal imagery."}`, nowFn())
		if err != nil {
			t.Fatalf("seed poem_ai_analyses: %v", err)
		}

		// Guest reads published poem with AI analysis and no email leakage.
		rrPub := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), "", nil)
		if rrPub.Code != http.StatusOK {
			t.Fatalf("guest get published = %d, body=%s", rrPub.Code, rrPub.Body.String())
		}
		if strings.Contains(rrPub.Body.String(), alice.Email) {
			t.Fatalf("public poem response leaked author email")
		}
		var pubResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rrPub.Body.Bytes(), &pubResp); err != nil {
			t.Fatalf("decode pubResp: %v", err)
		}
		if pubResp.Data.AIAnalysis == nil || pubResp.Data.AIAnalysis.Form != "Hece lyric" || pubResp.Data.AIAnalysis.IsStale {
			t.Fatalf("unexpected aiAnalysis: %+v", pubResp.Data.AIAnalysis)
		}

		// Owner reads own draft; guest and bob receive 404.
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+aliceDraftID.String(), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("owner get draft = %d, want 200", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+aliceDraftID.String(), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("guest get draft = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+aliceDraftID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner get draft = %d, want 404", rr.Code)
		}

		// Non-owner mutations: 403 on public published poem, 404 on draft.
		if rr := doReq(http.MethodPatch, "/api/v1/poems/"+alicePublishedID.String(), bob.Token, map[string]any{"title": "Hijacked"}); rr.Code != http.StatusForbidden {
			t.Fatalf("bob patch alice published = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/poems/"+alicePublishedID.String(), bob.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("bob delete alice published = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodPatch, "/api/v1/poems/"+aliceDraftID.String(), bob.Token, map[string]any{"title": "Hijacked"}); rr.Code != http.StatusNotFound {
			t.Fatalf("bob patch alice draft = %d, want 404", rr.Code)
		}

		// Bidirectional block: alice blocks bob -> bob sees 404 on poem, profile poems, and mutation.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, alice.ID, bob.ID); err != nil {
			t.Fatalf("insert block: %v", err)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked bob get alice poem = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/users/"+alice.Username+"/poems", bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked bob list alice poems = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodPatch, "/api/v1/poems/"+alicePublishedID.String(), bob.Token, map[string]any{"title": "X"}); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked bob patch alice poem = %d, want 404", rr.Code)
		}
		// Remove block so subsequent tests continue cleanly.
		if _, err := pool.Exec(ctx, `DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2`, alice.ID, bob.ID); err != nil {
			t.Fatalf("delete block: %v", err)
		}

		// Reverse block (bob blocks alice) -> bob still gets 404 on alice's poem.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, bob.ID, alice.ID); err != nil {
			t.Fatalf("insert reverse block: %v", err)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("reverse-blocked bob get alice poem = %d, want 404", rr.Code)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2`, bob.ID, alice.ID); err != nil {
			t.Fatalf("delete reverse block: %v", err)
		}

		// Hidden poem returns 404.
		if _, err := pool.Exec(ctx, `UPDATE poems SET is_hidden = TRUE WHERE id = $1`, alicePublishedID); err != nil {
			t.Fatalf("hide poem: %v", err)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("hidden poem get = %d, want 404", rr.Code)
		}
		if _, err := pool.Exec(ctx, `UPDATE poems SET is_hidden = FALSE WHERE id = $1`, alicePublishedID); err != nil {
			t.Fatalf("unhide poem: %v", err)
		}

		// Suspended author returns 404 on poem and profile poems.
		if _, err := pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, alice.ID); err != nil {
			t.Fatalf("suspend alice: %v", err)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("suspended author poem get = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/users/"+alice.Username+"/poems", "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("suspended author list poems = %d, want 404", rr.Code)
		}
		if _, err := pool.Exec(ctx, `UPDATE users SET status = 'active' WHERE id = $1`, alice.ID); err != nil {
			t.Fatalf("reactivate alice: %v", err)
		}
	})

	t.Run("PATCH recomputes prosody, replaces hashtags, marks AI stale, validates merged langs", func(t *testing.T) {
		// Reject changing language to existing secondary language ("en").
		rrConflict := doReq(http.MethodPatch, "/api/v1/poems/"+alicePublishedID.String(), alice.Token, map[string]any{
			"language": "en",
		})
		if rrConflict.Code != http.StatusUnprocessableEntity {
			t.Fatalf("patch language matching secondary = %d, want 422", rrConflict.Code)
		}

		newContent := "دل کی بات لبوں پر ہے\nشام کا رنگ نظر میں ہے\n\nرات کا چاند سفر میں ہے\nتیرا نام خبر میں ہے"
		rr := doReq(http.MethodPatch, "/api/v1/poems/"+alicePublishedID.String(), alice.Token, map[string]any{
			"title":              "Shab-e-Ghazal",
			"content":            newContent,
			"language":           "ur",
			"secondaryLanguages": []string{"en"},
			"hashtags":           []string{"#Ghazal", "urdu"},
		})
		if rr.Code != http.StatusOK {
			t.Fatalf("patch poem = %d, body=%s", rr.Code, rr.Body.String())
		}
		var updated struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &updated); err != nil {
			t.Fatalf("decode patch resp: %v", err)
		}
		if updated.Data.Content != newContent {
			t.Fatalf("content formatting not preserved: got %q", updated.Data.Content)
		}
		if !slices.Equal(updated.Data.Hashtags, []string{"ghazal", "urdu"}) {
			t.Fatalf("hashtags = %+v, want [ghazal urdu]", updated.Data.Hashtags)
		}
		if updated.Data.ProsodyResult == nil || updated.Data.ProsodyResult.Language != "ur" || updated.Data.ProsodyResult.Meter.System != "radif_qafia" {
			t.Fatalf("expected updated Urdu prosody, got %+v", updated.Data.ProsodyResult)
		}
		if updated.Data.AIAnalysis == nil || !updated.Data.AIAnalysis.IsStale {
			t.Fatalf("expected aiAnalysis.isStale=true after published edit, got %+v", updated.Data.AIAnalysis)
		}
		if langs := getSelectedLanguages(alice.ID); !slices.Contains(langs, "ur") {
			t.Fatalf("expected ur auto-added on published language edit, got %+v", langs)
		}
	})

	t.Run("state transitions, conflict guards, published_at preservation and delete cascades", func(t *testing.T) {
		// Invalid transitions on draft.
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/unpublish", alice.Token, nil); rr.Code != http.StatusConflict {
			t.Fatalf("unpublish draft = %d, want 409", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/archive", alice.Token, nil); rr.Code != http.StatusConflict {
			t.Fatalf("archive draft = %d, want 409", rr.Code)
		}

		// Publish draft (+1 -> 2).
		advanceClock(2 * time.Minute)
		rrPub := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/publish", alice.Token, nil)
		if rrPub.Code != http.StatusOK {
			t.Fatalf("publish draft = %d, body=%s", rrPub.Code, rrPub.Body.String())
		}
		var pubResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rrPub.Body.Bytes(), &pubResp); err != nil {
			t.Fatalf("decode publish draft: %v", err)
		}
		origPublishedAt := pubResp.Data.PublishedAt
		if origPublishedAt == nil {
			t.Fatal("expected non-nil publishedAt")
		}
		if got := getPoemsCount(alice.ID); got != 2 {
			t.Fatalf("poems_count after publish = %d, want 2", got)
		}

		// Double publish -> 409, count unchanged.
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/publish", alice.Token, nil); rr.Code != http.StatusConflict {
			t.Fatalf("double publish = %d, want 409", rr.Code)
		}
		if got := getPoemsCount(alice.ID); got != 2 {
			t.Fatalf("poems_count after 409 publish = %d, want 2", got)
		}

		// Archive published (-1 -> 1).
		rrArch := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/archive", alice.Token, nil)
		if rrArch.Code != http.StatusOK {
			t.Fatalf("archive published = %d, body=%s", rrArch.Code, rrArch.Body.String())
		}
		if got := getPoemsCount(alice.ID); got != 1 {
			t.Fatalf("poems_count after archive = %d, want 1", got)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+aliceDraftID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner get archived = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+aliceDraftID.String(), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("owner get archived = %d, want 200", rr.Code)
		}

		// Republish archived (+1 -> 2), preserving original published_at.
		advanceClock(10 * time.Minute)
		rrRepub := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/publish", alice.Token, nil)
		if rrRepub.Code != http.StatusOK {
			t.Fatalf("republish archived = %d, body=%s", rrRepub.Code, rrRepub.Body.String())
		}
		var repubResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rrRepub.Body.Bytes(), &repubResp); err != nil {
			t.Fatalf("decode republish: %v", err)
		}
		if repubResp.Data.PublishedAt == nil || !repubResp.Data.PublishedAt.Equal(*origPublishedAt) {
			t.Fatalf("republish changed publishedAt: got %v, want %v", repubResp.Data.PublishedAt, origPublishedAt)
		}
		if got := getPoemsCount(alice.ID); got != 2 {
			t.Fatalf("poems_count after republish = %d, want 2", got)
		}

		// Unpublish (-1 -> 1).
		rrUnpub := doReq(http.MethodPost, "/api/v1/poems/"+aliceDraftID.String()+"/unpublish", alice.Token, nil)
		if rrUnpub.Code != http.StatusOK {
			t.Fatalf("unpublish = %d, body=%s", rrUnpub.Code, rrUnpub.Body.String())
		}
		if got := getPoemsCount(alice.ID); got != 1 {
			t.Fatalf("poems_count after unpublish = %d, want 1", got)
		}

		// Delete draft leaves poems_count unchanged (1).
		if rr := doReq(http.MethodDelete, "/api/v1/poems/"+aliceDraftID.String(), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("delete draft = %d, want 204", rr.Code)
		}
		if got := getPoemsCount(alice.ID); got != 1 {
			t.Fatalf("poems_count after delete draft = %d, want 1", got)
		}

		// Seed a collection containing alicePublishedID, then delete alicePublishedID.
		collID, _ := uuid.NewV7()
		_, err := pool.Exec(ctx, `
			INSERT INTO collections (id, owner_id, name, is_public, poems_count)
			VALUES ($1, $2, 'Winter Chapbook', TRUE, 1)
		`, collID, alice.ID)
		if err != nil {
			t.Fatalf("seed collection: %v", err)
		}
		_, err = pool.Exec(ctx, `INSERT INTO collection_poems (collection_id, poem_id) VALUES ($1, $2)`, collID, alicePublishedID)
		if err != nil {
			t.Fatalf("seed collection_poems: %v", err)
		}

		if rr := doReq(http.MethodDelete, "/api/v1/poems/"+alicePublishedID.String(), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("delete published = %d, want 204", rr.Code)
		}
		if got := getPoemsCount(alice.ID); got != 0 {
			t.Fatalf("poems_count after delete published = %d, want 0", got)
		}
		var collCount int32
		if err := pool.QueryRow(ctx, `SELECT poems_count FROM collections WHERE id = $1`, collID).Scan(&collCount); err != nil {
			t.Fatalf("query collection poems_count: %v", err)
		}
		if collCount != 0 {
			t.Fatalf("collection poems_count after poem delete = %d, want 0", collCount)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/"+alicePublishedID.String(), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("get deleted poem = %d, want 404", rr.Code)
		}
	})

	t.Run("cursor pagination for mine and user profile poems", func(t *testing.T) {
		// Create 5 published poems (3 en, 2 ur), 2 drafts, 1 archived, and 1 hidden published for bob.
		var expectedPubIDs []uuid.UUID
		for i := 0; i < 5; i++ {
			advanceClock(time.Second)
			lang := "en"
			if i%2 == 1 {
				lang = "ur"
			}
			rr := doReq(http.MethodPost, "/api/v1/poems", bob.Token, map[string]any{
				"title":    fmt.Sprintf("Bob Published %d", i),
				"content":  fmt.Sprintf("Line one for poem number %d\nLine two closes the stanza", i),
				"language": lang,
				"hashtags": []string{fmt.Sprintf("tag%d", i)},
				"publish":  true,
			})
			if rr.Code != http.StatusCreated {
				t.Fatalf("seed bob pub %d = %d %s", i, rr.Code, rr.Body.String())
			}
			var r struct {
				Data poems.PoemDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &r)
			expectedPubIDs = append(expectedPubIDs, r.Data.ID)
		}
		slices.Reverse(expectedPubIDs) // Newest published_at DESC first.

		// 1 hidden published poem (must be excluded from /users/{username}/poems).
		advanceClock(time.Second)
		rrHidden := doReq(http.MethodPost, "/api/v1/poems", bob.Token, map[string]any{
			"title":    "Hidden Poem",
			"content":  "Hidden stanza line one\nHidden stanza line two",
			"language": "en",
			"publish":  true,
		})
		var hiddenResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrHidden.Body.Bytes(), &hiddenResp)
		if _, err := pool.Exec(ctx, `UPDATE poems SET is_hidden = TRUE WHERE id = $1`, hiddenResp.Data.ID); err != nil {
			t.Fatalf("hide bob poem: %v", err)
		}

		// 2 drafts.
		for i := 0; i < 2; i++ {
			advanceClock(time.Second)
			rr := doReq(http.MethodPost, "/api/v1/poems", bob.Token, map[string]any{
				"title":    fmt.Sprintf("Bob Draft %d", i),
				"content":  fmt.Sprintf("Draft line one %d\nDraft line two %d", i, i),
				"language": "en",
				"publish":  false,
			})
			if rr.Code != http.StatusCreated {
				t.Fatalf("seed bob draft %d = %d", i, rr.Code)
			}
		}

		// Walk /users/bob_poet/poems with limit=2 across 3 pages.
		var gotIDs []uuid.UUID
		cursor := ""
		for page := 0; page < 5; page++ {
			path := fmt.Sprintf("/api/v1/users/%s/poems?limit=2", bob.Username)
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			rr := doReq(http.MethodGet, path, "", nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("page %d status = %d %s", page, rr.Code, rr.Body.String())
			}
			var pageResp struct {
				Data       []poems.PoemDTO     `json:"data"`
				Pagination poems.PaginationDTO `json:"pagination"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &pageResp); err != nil {
				t.Fatalf("decode page %d: %v", page, err)
			}
			for _, item := range pageResp.Data {
				gotIDs = append(gotIDs, item.ID)
				if len(item.Hashtags) != 1 {
					t.Errorf("expected 1 batch-loaded hashtag on %s, got %+v", item.ID, item.Hashtags)
				}
			}
			if !pageResp.Pagination.HasMore {
				break
			}
			cursor = pageResp.Pagination.NextCursor
		}
		if !slices.Equal(gotIDs, expectedPubIDs) {
			t.Fatalf("paginated user poems = %v, want %v", gotIDs, expectedPubIDs)
		}

		// Language filter on /users/{username}/poems.
		rrUR := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/poems?language=ur", bob.Username), "", nil)
		if rrUR.Code != http.StatusOK {
			t.Fatalf("ur filter status = %d", rrUR.Code)
		}
		var urResp struct {
			Data []poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrUR.Body.Bytes(), &urResp)
		if len(urResp.Data) != 2 {
			t.Fatalf("ur filter count = %d, want 2", len(urResp.Data))
		}

		// Validation errors on list endpoints.
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/poems?language=zz", bob.Username), "", nil); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid language filter = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/mine?status=bogus", bob.Token, nil); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid status filter = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/mine?limit=51", bob.Token, nil); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("limit=51 = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/poems/mine?cursor=invalid!", bob.Token, nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("invalid cursor = %d, want 400", rr.Code)
		}

		// Walk /poems/mine?status=draft&limit=1.
		draftCount := 0
		cursor = ""
		for page := 0; page < 5; page++ {
			path := "/api/v1/poems/mine?status=draft&limit=1"
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			rr := doReq(http.MethodGet, path, bob.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("mine draft page %d = %d %s", page, rr.Code, rr.Body.String())
			}
			var r struct {
				Data       []poems.PoemDTO     `json:"data"`
				Pagination poems.PaginationDTO `json:"pagination"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &r)
			draftCount += len(r.Data)
			if !r.Pagination.HasMore {
				break
			}
			cursor = r.Pagination.NextCursor
		}
		if draftCount != 2 {
			t.Fatalf("mine draft count = %d, want 2", draftCount)
		}
	})

	t.Run("parallel concurrency on publish and unpublish-vs-delete preserves poems_count", func(t *testing.T) {
		concUser := createUser("conc_poet", true, "en", []string{"en"})

		rrDraft := doReq(http.MethodPost, "/api/v1/poems", concUser.Token, map[string]any{
			"title":    "Race Draft",
			"content":  "Ten requests arrive at once\nOnly one should publish this verse",
			"language": "en",
			"publish":  false,
		})
		if rrDraft.Code != http.StatusCreated {
			t.Fatalf("create race draft = %d", rrDraft.Code)
		}
		var dResp struct {
			Data poems.PoemDTO `json:"data"`
		}
		_ = json.Unmarshal(rrDraft.Body.Bytes(), &dResp)

		const workers = 10
		var wg sync.WaitGroup
		codes := make([]int, workers)
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				rr := doReq(http.MethodPost, "/api/v1/poems/"+dResp.Data.ID.String()+"/publish", concUser.Token, nil)
				codes[idx] = rr.Code
			}(i)
		}
		close(start)
		wg.Wait()

		okCount, conflictCount := 0, 0
		for _, c := range codes {
			switch c {
			case http.StatusOK:
				okCount++
			case http.StatusConflict:
				conflictCount++
			default:
				t.Errorf("unexpected status in parallel publish: %d", c)
			}
		}
		if okCount != 1 || conflictCount != workers-1 {
			t.Fatalf("parallel publish outcomes: ok=%d conflict=%d, want 1 and %d", okCount, conflictCount, workers-1)
		}
		if got := getPoemsCount(concUser.ID); got != 1 {
			t.Fatalf("poems_count after parallel publish = %d, want 1", got)
		}

		// Race unpublish vs delete on the same published poem.
		var wg2 sync.WaitGroup
		start2 := make(chan struct{})
		wg2.Add(2)
		go func() {
			defer wg2.Done()
			<-start2
			_ = doReq(http.MethodPost, "/api/v1/poems/"+dResp.Data.ID.String()+"/unpublish", concUser.Token, nil)
		}()
		go func() {
			defer wg2.Done()
			<-start2
			_ = doReq(http.MethodDelete, "/api/v1/poems/"+dResp.Data.ID.String(), concUser.Token, nil)
		}()
		close(start2)
		wg2.Wait()

		if got := getPoemsCount(concUser.ID); got != 0 {
			t.Fatalf("poems_count after parallel unpublish+delete = %d, want 0", got)
		}
	})

	t.Run("publish rate limit enforces 10/hr per user without blocking drafts", func(t *testing.T) {
		rlUser := createUser("rl_poet", true, "en", []string{"en"})

		for i := 0; i < 10; i++ {
			rr := doReq(http.MethodPost, "/api/v1/poems", rlUser.Token, map[string]any{
				"title":    fmt.Sprintf("Rate Poem %d", i),
				"content":  fmt.Sprintf("Poem %d line one\nPoem %d line two", i, i),
				"language": "en",
				"publish":  true,
			})
			if rr.Code != http.StatusCreated {
				t.Fatalf("publish #%d = %d %s, want 201", i+1, rr.Code, rr.Body.String())
			}
		}

		rr11 := doReq(http.MethodPost, "/api/v1/poems", rlUser.Token, map[string]any{
			"title":    "Rate Poem 11",
			"content":  "Eleventh poem should hit hourly publish rate limit",
			"language": "en",
			"publish":  true,
		})
		if rr11.Code != http.StatusTooManyRequests {
			t.Fatalf("11th publish = %d %s, want 429", rr11.Code, rr11.Body.String())
		}
		if rr11.Header().Get("Retry-After") == "" {
			t.Fatalf("429 response missing Retry-After header")
		}

		// Draft creation is NOT blocked by publish rate limit.
		rrDraft := doReq(http.MethodPost, "/api/v1/poems", rlUser.Token, map[string]any{
			"title":    "Still Allowed Draft",
			"content":  "Draft creation remains open even when publish quota is reached",
			"language": "en",
			"publish":  false,
		})
		if rrDraft.Code != http.StatusCreated {
			t.Fatalf("draft while publish-limited = %d %s, want 201", rrDraft.Code, rrDraft.Body.String())
		}
	})
}
