package poems_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
)

func TestCollectionValidationHelpers(t *testing.T) {
	t.Run("create validation trims, NFC-normalizes, and enforces rune bounds", func(t *testing.T) {
		clean, fields := poems.ValidateCreateCollectionInput(poems.CreateCollectionInput{
			Name:        "  Sufi Odes e\u0301  ",
			Description: "  " + strings.Repeat("ق", 300) + "  ",
		})
		if len(fields) > 0 {
			t.Fatalf("unexpected validation errors: %+v", fields)
		}
		if clean.Name != "Sufi Odes é" {
			t.Fatalf("Name = %q, want %q", clean.Name, "Sufi Odes é")
		}
		if !clean.IsPublic {
			t.Fatalf("IsPublic = false, want default true")
		}

		isPrivate := false
		cleanPriv, fields := poems.ValidateCreateCollectionInput(poems.CreateCollectionInput{
			Name:     strings.Repeat("ش", 80),
			IsPublic: &isPrivate,
		})
		if len(fields) > 0 || cleanPriv.IsPublic {
			t.Fatalf("80-rune private collection failed: clean=%+v fields=%+v", cleanPriv, fields)
		}

		for _, tc := range []struct {
			name      string
			in        poems.CreateCollectionInput
			wantField string
		}{
			{"empty name", poems.CreateCollectionInput{Name: "   "}, "name"},
			{"81-rune name", poems.CreateCollectionInput{Name: strings.Repeat("a", 81)}, "name"},
			{"301-rune description", poems.CreateCollectionInput{Name: "Valid", Description: strings.Repeat("b", 301)}, "description"},
		} {
			_, got := poems.ValidateCreateCollectionInput(tc.in)
			if len(got[tc.wantField]) == 0 {
				t.Errorf("%s: expected error on %q, got %+v", tc.name, tc.wantField, got)
			}
		}
	})

	t.Run("update validation rejects empty payload and validates partial fields", func(t *testing.T) {
		if _, fields := poems.ValidateUpdateCollectionInput(poems.UpdateCollectionInput{}); len(fields["body"]) == 0 {
			t.Fatalf("expected body validation error on empty PATCH payload, got %+v", fields)
		}

		newName := "  Renamed Chapbook  "
		clean, fields := poems.ValidateUpdateCollectionInput(poems.UpdateCollectionInput{Name: &newName})
		if len(fields) > 0 || clean.Name == nil || *clean.Name != "Renamed Chapbook" || clean.Description != nil || clean.IsPublic != nil {
			t.Fatalf("unexpected partial update result: clean=%+v fields=%+v", clean, fields)
		}

		tooLong := strings.Repeat("x", 81)
		if _, fields := poems.ValidateUpdateCollectionInput(poems.UpdateCollectionInput{Name: &tooLong}); len(fields["name"]) == 0 {
			t.Fatalf("expected name error on 81-rune update, got %+v", fields)
		}
	})
}

func TestCollectionsIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_collections_test"),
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

	currentNow := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return currentNow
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
		req.RemoteAddr = "203.0.113.20:12345"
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
	createUser := func(username string, verified bool, primaryLang string) testUser {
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
		`, id, email, username, strings.ToUpper(username[:1])+username[1:], hash, verified, now, primaryLang, []string{primaryLang})
		if err != nil {
			t.Fatalf("insert user %s: %v", username, err)
		}
		sess, errResp := authSvc.Login(ctx, auth.LoginInput{
			Email:    email,
			Password: "super-secret-passphrase",
		}, auth.RequestMetadata{
			ClientIP:  "203.0.113.20",
			UserAgent: "collections-test",
		})
		if errResp != nil {
			t.Fatalf("login %s failed: %+v", username, errResp)
		}
		return testUser{ID: id, Username: username, Token: sess.Session.AccessToken}
	}

	createPoem := func(token, title, content, lang string, hashtags []string, publish bool) poems.PoemDTO {
		t.Helper()
		rr := doReq(http.MethodPost, "/api/v1/poems", token, map[string]any{
			"title":    title,
			"content":  content,
			"language": lang,
			"hashtags": hashtags,
			"publish":  publish,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("create poem %q = %d %s", title, rr.Code, rr.Body.String())
		}
		var out struct {
			Data poems.PoemDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode poem: %v", err)
		}
		return out.Data
	}

	createCollection := func(token, name, desc string, isPublic *bool) poems.CollectionDTO {
		body := map[string]any{
			"name":        name,
			"description": desc,
		}
		if isPublic != nil {
			body["isPublic"] = *isPublic
		}
		rr := doReq(http.MethodPost, "/api/v1/collections", token, body)
		if rr.Code != http.StatusCreated {
			t.Fatalf("create collection %q = %d %s", name, rr.Code, rr.Body.String())
		}
		var out struct {
			Data poems.CollectionDTO `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode collection: %v", err)
		}
		return out.Data
	}

	unverified := createUser("unverified_col", false, "en")
	alice := createUser("alice_col", true, "en")
	bob := createUser("bob_col", true, "ur")
	carol := createUser("carol_col", true, "tr")

	t.Run("create validation, email verification gate, and 50-collection concurrent limit", func(t *testing.T) {
		rrUnauth := doReq(http.MethodPost, "/api/v1/collections", "", map[string]any{"name": "Guest"})
		if rrUnauth.Code != http.StatusUnauthorized {
			t.Fatalf("guest create = %d, want 401", rrUnauth.Code)
		}

		rrUnver := doReq(http.MethodPost, "/api/v1/collections", unverified.Token, map[string]any{"name": "Unverified"})
		if rrUnver.Code != http.StatusForbidden {
			t.Fatalf("unverified create = %d %s, want 403", rrUnver.Code, rrUnver.Body.String())
		}
		var env platform.ErrorResponse
		_ = json.Unmarshal(rrUnver.Body.Bytes(), &env)
		if env.ErrorBody.Code != platform.CodeEmailNotVerified {
			t.Fatalf("unverified error code = %q, want EMAIL_NOT_VERIFIED", env.ErrorBody.Code)
		}

		rrInvalid := doReq(http.MethodPost, "/api/v1/collections", alice.Token, map[string]any{"name": "   "})
		if rrInvalid.Code != http.StatusUnprocessableEntity {
			t.Fatalf("empty name = %d, want 422", rrInvalid.Code)
		}

		limitUser := createUser("limit_poet", true, "en")
		for i := 0; i < 49; i++ {
			rr := doReq(http.MethodPost, "/api/v1/collections", limitUser.Token, map[string]any{
				"name": fmt.Sprintf("Chapbook %02d", i+1),
			})
			if rr.Code != http.StatusCreated {
				t.Fatalf("seed collection #%d = %d %s", i+1, rr.Code, rr.Body.String())
			}
		}

		const workers = 5
		var wg sync.WaitGroup
		codes := make([]int, workers)
		bodies := make([][]byte, workers)
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				rr := doReq(http.MethodPost, "/api/v1/collections", limitUser.Token, map[string]any{
					"name": fmt.Sprintf("Race Chapbook %d", idx),
				})
				codes[idx] = rr.Code
				bodies[idx] = rr.Body.Bytes()
			}(i)
		}
		close(start)
		wg.Wait()

		createdCount, rejectedCount := 0, 0
		for i, c := range codes {
			switch c {
			case http.StatusCreated:
				createdCount++
			case http.StatusUnprocessableEntity:
				rejectedCount++
				var errEnv platform.ErrorResponse
				_ = json.Unmarshal(bodies[i], &errEnv)
				if len(errEnv.ErrorBody.Fields["collections"]) == 0 {
					t.Errorf("422 body missing fields.collections: %s", string(bodies[i]))
				}
			default:
				t.Errorf("unexpected status at cap race: %d %s", c, string(bodies[i]))
			}
		}
		if createdCount != 1 || rejectedCount != workers-1 {
			t.Fatalf("concurrent cap outcomes: created=%d rejected=%d, want 1 and %d", createdCount, rejectedCount, workers-1)
		}

		var dbTotal int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM collections WHERE owner_id = $1`, limitUser.ID).Scan(&dbTotal); err != nil {
			t.Fatalf("count limitUser collections: %v", err)
		}
		if dbTotal != 50 {
			t.Fatalf("db collection count = %d, want 50", dbTotal)
		}
	})

	t.Run("public/private visibility, PATCH/DELETE IDOR, and list cursor pagination", func(t *testing.T) {
		var createdIDs []uuid.UUID
		for i := 1; i <= 3; i++ {
			isPub := i != 2
			rr := doReq(http.MethodPost, "/api/v1/collections", alice.Token, map[string]any{
				"name":        fmt.Sprintf("Alice Vol %d", i),
				"description": fmt.Sprintf("Description %d", i),
				"isPublic":    isPub,
			})
			if rr.Code != http.StatusCreated {
				t.Fatalf("create Alice Vol %d = %d %s", i, rr.Code, rr.Body.String())
			}
			var resp struct {
				Data poems.CollectionDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &resp)
			createdIDs = append(createdIDs, resp.Data.ID)
			// Stagger created_at deterministically for keyset cursor verification.
			_, err := pool.Exec(ctx, `UPDATE collections SET created_at = $2 WHERE id = $1`, resp.Data.ID, currentNow.Add(time.Duration(i)*time.Minute))
			if err != nil {
				t.Fatalf("stagger created_at: %v", err)
			}
		}
		privateID := createdIDs[1]
		publicID := createdIDs[2]

		// Owner sees all 3 (public + private) across paginated limit=2.
		rrPage1 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections?limit=2", alice.Username), alice.Token, nil)
		if rrPage1.Code != http.StatusOK {
			t.Fatalf("owner list page 1 = %d %s", rrPage1.Code, rrPage1.Body.String())
		}
		var page1 struct {
			Data       []poems.CollectionDTO `json:"data"`
			Pagination poems.PaginationDTO   `json:"pagination"`
		}
		_ = json.Unmarshal(rrPage1.Body.Bytes(), &page1)
		if len(page1.Data) != 2 || !page1.Pagination.HasMore || page1.Pagination.NextCursor == "" {
			t.Fatalf("owner page 1 unexpected: len=%d pagination=%+v", len(page1.Data), page1.Pagination)
		}
		rrPage2 := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections?limit=2&cursor=%s", alice.Username, page1.Pagination.NextCursor), alice.Token, nil)
		if rrPage2.Code != http.StatusOK {
			t.Fatalf("owner list page 2 = %d", rrPage2.Code)
		}
		var page2 struct {
			Data       []poems.CollectionDTO `json:"data"`
			Pagination poems.PaginationDTO   `json:"pagination"`
		}
		_ = json.Unmarshal(rrPage2.Body.Bytes(), &page2)
		if len(page2.Data) != 1 || page2.Pagination.HasMore {
			t.Fatalf("owner page 2 unexpected: len=%d pagination=%+v", len(page2.Data), page2.Pagination)
		}
		if page1.Data[0].ID != createdIDs[2] || page1.Data[1].ID != createdIDs[1] || page2.Data[0].ID != createdIDs[0] {
			t.Fatalf("unexpected ordering: %s, %s, %s", page1.Data[0].ID, page1.Data[1].ID, page2.Data[0].ID)
		}

		// Guest and Bob see only public (2 collections).
		for _, tok := range []string{"", bob.Token} {
			rrVis := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections", alice.Username), tok, nil)
			if rrVis.Code != http.StatusOK {
				t.Fatalf("visitor list = %d", rrVis.Code)
			}
			var vis struct {
				Data []poems.CollectionDTO `json:"data"`
			}
			_ = json.Unmarshal(rrVis.Body.Bytes(), &vis)
			if len(vis.Data) != 2 {
				t.Fatalf("visitor count = %d, want 2", len(vis.Data))
			}
			for _, c := range vis.Data {
				if !c.IsPublic {
					t.Fatalf("private collection leaked to visitor: %+v", c)
				}
			}
		}

		// Private detail: owner 200, guest & bob 404.
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+privateID.String(), alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("owner get private = %d, want 200", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+privateID.String(), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("guest get private = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+privateID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("other user get private = %d, want 404", rr.Code)
		}

		// Invalid UUIDs & invalid list params.
		if rr := doReq(http.MethodGet, "/api/v1/collections/not-a-uuid", "", nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("invalid uuid = %d, want 400", rr.Code)
		}
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections?cursor=bad!", alice.Username), "", nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("bad cursor = %d, want 400", rr.Code)
		}
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections?limit=51", alice.Username), "", nil); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("limit=51 = %d, want 422", rr.Code)
		}

		// PATCH validation, partial update, and IDOR 403.
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+publicID.String(), alice.Token, map[string]any{}); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("empty PATCH = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+publicID.String(), bob.Token, map[string]any{"name": "Hijack"}); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner PATCH = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+uuid.NewString(), alice.Token, map[string]any{"name": "Missing"}); rr.Code != http.StatusNotFound {
			t.Fatalf("missing PATCH = %d, want 404", rr.Code)
		}
		rrPatch := doReq(http.MethodPatch, "/api/v1/collections/"+publicID.String(), alice.Token, map[string]any{
			"name": "Alice Final Anthology",
		})
		if rrPatch.Code != http.StatusOK {
			t.Fatalf("owner PATCH = %d %s", rrPatch.Code, rrPatch.Body.String())
		}
		var patched struct {
			Data poems.CollectionDTO `json:"data"`
		}
		_ = json.Unmarshal(rrPatch.Body.Bytes(), &patched)
		if patched.Data.Name != "Alice Final Anthology" || patched.Data.Description != "Description 3" || !patched.Data.IsPublic {
			t.Fatalf("partial PATCH did not retain omitted fields: %+v", patched.Data)
		}

		// DELETE IDOR 403, missing 404, owner 204.
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+createdIDs[0].String(), bob.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner DELETE = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+uuid.NewString(), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("missing DELETE = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+createdIDs[0].String(), alice.Token, nil); rr.Code != http.StatusNoContent {
			t.Fatalf("owner DELETE = %d, want 204", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+createdIDs[0].String(), alice.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("get deleted collection = %d, want 404", rr.Code)
		}
	})

	t.Run("add/remove poems, curation rules, idempotency, concurrency, read filtering, and blocks", func(t *testing.T) {
		rrCol := doReq(http.MethodPost, "/api/v1/collections", alice.Token, map[string]any{
			"name":        "Multilingual Diwan",
			"description": "English, Urdu, and Turkish verses",
		})
		if rrCol.Code != http.StatusCreated {
			t.Fatalf("create Multilingual Diwan = %d", rrCol.Code)
		}
		var colResp struct {
			Data poems.CollectionDTO `json:"data"`
		}
		_ = json.Unmarshal(rrCol.Body.Bytes(), &colResp)
		colID := colResp.Data.ID

		draftPoem := createPoem(alice.Token, "Private Draft", "Unfinished stanza\nKept in desk drawer", "en", nil, false)
		archivedPoem := createPoem(alice.Token, "To Archive", "Once published\nThen placed in archive", "en", nil, true)
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+archivedPoem.ID.String()+"/archive", alice.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("archive poem = %d", rr.Code)
		}
		hiddenPoem := createPoem(bob.Token, "Hidden Verse", "Moderated verse\nShould not be collected", "en", nil, true)
		if _, err := pool.Exec(ctx, `UPDATE poems SET is_hidden = TRUE WHERE id = $1`, hiddenPoem.ID); err != nil {
			t.Fatalf("hide poem: %v", err)
		}

		alicePub := createPoem(alice.Token, "Morning Rain", "Soft droplets fall\nAcross the courtyard stone", "en", []string{"rain"}, true)
		bobPub := createPoem(bob.Token, "شام کا منظر", "شام کے سائے ڈھل رہے ہیں\nچراغ یاد کے جل رہے ہیں", "ur", []string{"ghazal"}, true)
		carolPub := createPoem(carol.Token, "Konya Akşamı", "Akşam güneş batar\nŞiir başlar burada", "tr", []string{"aksam"}, true)

		// Validation & IDOR checks.
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": "not-a-uuid"}); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid poemId = %d, want 422", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", bob.Token, map[string]any{"poemId": bobPub.ID.String()}); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner add poem = %d, want 403", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+colID.String()+"/poems/"+alicePub.ID.String(), bob.Token, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("non-owner remove poem = %d, want 403", rr.Code)
		}

		// Reject draft, archived, hidden, missing poems -> 404.
		for _, badID := range []uuid.UUID{draftPoem.ID, archivedPoem.ID, hiddenPoem.ID, uuid.New()} {
			if rr := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": badID.String()}); rr.Code != http.StatusNotFound {
				t.Fatalf("add ineligible poem %s = %d, want 404", badID, rr.Code)
			}
		}

		// Add own + others' published poems + verify idempotency.
		for idx, p := range []poems.PoemDTO{alicePub, bobPub, carolPub} {
			rrAdd := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": p.ID.String()})
			if rrAdd.Code != http.StatusOK {
				t.Fatalf("add poem #%d = %d %s", idx+1, rrAdd.Code, rrAdd.Body.String())
			}
			var st struct {
				Data poems.CollectionPoemStatusDTO `json:"data"`
			}
			_ = json.Unmarshal(rrAdd.Body.Bytes(), &st)
			if !st.Data.InCollection || int(st.Data.PoemsCount) != idx+1 {
				t.Fatalf("add poem #%d status = %+v", idx+1, st.Data)
			}
			// Stagger added_at for deterministic order.
			_, err := pool.Exec(ctx, `UPDATE collection_poems SET added_at = $3 WHERE collection_id = $1 AND poem_id = $2`, colID, p.ID, currentNow.Add(time.Duration(idx+1)*time.Minute))
			if err != nil {
				t.Fatalf("stagger added_at: %v", err)
			}
		}

		// Idempotent repeat add does not increment poems_count.
		rrDup := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": bobPub.ID.String()})
		if rrDup.Code != http.StatusOK {
			t.Fatalf("duplicate add = %d", rrDup.Code)
		}
		var dupSt struct {
			Data poems.CollectionPoemStatusDTO `json:"data"`
		}
		_ = json.Unmarshal(rrDup.Body.Bytes(), &dupSt)
		if dupSt.Data.PoemsCount != 3 {
			t.Fatalf("duplicate add poemsCount = %d, want 3", dupSt.Data.PoemsCount)
		}

		// Viewer engagement flags + hashtags + cursor pagination on GET /collections/{id}.
		if _, err := pool.Exec(ctx, `INSERT INTO follows (follower_id, following_id) VALUES ($1, $2)`, alice.ID, bob.ID); err != nil {
			t.Fatalf("seed follow: %v", err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO poem_likes (user_id, poem_id) VALUES ($1, $2)`, alice.ID, bobPub.ID); err != nil {
			t.Fatalf("seed like: %v", err)
		}

		var collected []poems.PoemDTO
		cursor := ""
		for page := 0; page < 5; page++ {
			path := fmt.Sprintf("/api/v1/collections/%s?limit=1", colID)
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			rr := doReq(http.MethodGet, path, alice.Token, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("get collection page %d = %d %s", page, rr.Code, rr.Body.String())
			}
			var det struct {
				Data       poems.CollectionDetailDTO `json:"data"`
				Pagination poems.PaginationDTO       `json:"pagination"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &det)
			collected = append(collected, det.Data.Poems...)
			if !det.Pagination.HasMore {
				break
			}
			cursor = det.Pagination.NextCursor
		}
		if len(collected) != 3 {
			t.Fatalf("collected poems = %d, want 3", len(collected))
		}
		if collected[0].ID != carolPub.ID || collected[1].ID != bobPub.ID || collected[2].ID != alicePub.ID {
			t.Fatalf("unexpected poem order: %s, %s, %s", collected[0].ID, collected[1].ID, collected[2].ID)
		}
		if !collected[1].Author.IsFollowing || !collected[1].IsLiked || len(collected[1].Hashtags) != 1 || collected[1].Hashtags[0] != "ghazal" {
			t.Fatalf("bob poem hydration mismatch: %+v", collected[1])
		}

		// Read filtering: unpublishing bobPub hides it from GET without deleting collection_poems; re-publishing restores it.
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+bobPub.ID.String()+"/unpublish", bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("unpublish bobPub = %d", rr.Code)
		}
		rrFiltered := doReq(http.MethodGet, "/api/v1/collections/"+colID.String(), alice.Token, nil)
		var filteredDet struct {
			Data poems.CollectionDetailDTO `json:"data"`
		}
		_ = json.Unmarshal(rrFiltered.Body.Bytes(), &filteredDet)
		if len(filteredDet.Data.Poems) != 2 {
			t.Fatalf("after unpublish, visible poems = %d, want 2", len(filteredDet.Data.Poems))
		}
		if rr := doReq(http.MethodPost, "/api/v1/poems/"+bobPub.ID.String()+"/publish", bob.Token, nil); rr.Code != http.StatusOK {
			t.Fatalf("republish bobPub = %d", rr.Code)
		}

		// Bidirectional block between viewer (bob) and carol hides carol's poem on read; block with owner hides entire collection.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, carol.ID, bob.ID); err != nil {
			t.Fatalf("seed carol->bob block: %v", err)
		}
		rrBobView := doReq(http.MethodGet, "/api/v1/collections/"+colID.String(), bob.Token, nil)
		var bobView struct {
			Data poems.CollectionDetailDTO `json:"data"`
		}
		_ = json.Unmarshal(rrBobView.Body.Bytes(), &bobView)
		if len(bobView.Data.Poems) != 2 {
			t.Fatalf("bob view after carol block = %d, want 2", len(bobView.Data.Poems))
		}
		// Alice cannot add another poem by carol if alice blocks carol.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, alice.ID, carol.ID); err != nil {
			t.Fatalf("seed alice->carol block: %v", err)
		}
		carolPub2 := createPoem(carol.Token, "Another Turkish Verse", "Güneş doğar yeni güne\nUmut dolar her gönüle", "tr", nil, true)
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": carolPub2.ID.String()}); rr.Code != http.StatusNotFound {
			t.Fatalf("add blocked author's poem = %d, want 404", rr.Code)
		}
		// Block between viewer (bob) and collection owner (alice) hides profile collections & collection detail -> 404.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, bob.ID, alice.ID); err != nil {
			t.Fatalf("seed bob->alice block: %v", err)
		}
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections", alice.Username), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked viewer profile collections = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+colID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked viewer collection detail = %d, want 404", rr.Code)
		}

		// Remove poem & idempotent repeat remove.
		rrRem := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/collections/%s/poems/%s", colID, carolPub.ID), alice.Token, nil)
		if rrRem.Code != http.StatusOK {
			t.Fatalf("remove poem = %d %s", rrRem.Code, rrRem.Body.String())
		}
		var remSt struct {
			Data poems.CollectionPoemStatusDTO `json:"data"`
		}
		_ = json.Unmarshal(rrRem.Body.Bytes(), &remSt)
		if remSt.Data.InCollection || remSt.Data.PoemsCount != 2 {
			t.Fatalf("remove status = %+v, want inCollection=false poemsCount=2", remSt.Data)
		}
		rrRemDup := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/collections/%s/poems/%s", colID, carolPub.ID), alice.Token, nil)
		if rrRemDup.Code != http.StatusOK {
			t.Fatalf("repeat remove = %d", rrRemDup.Code)
		}
		_ = json.Unmarshal(rrRemDup.Body.Bytes(), &remSt)
		if remSt.Data.PoemsCount != 2 {
			t.Fatalf("repeat remove poemsCount = %d, want 2", remSt.Data.PoemsCount)
		}

		// Parallel duplicate adds & parallel add-vs-remove maintain exact poems_count.
		racePoem := createPoem(alice.Token, "Race Verse", "Concurrent requests test\nAtomic counter stays exact", "en", nil, true)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_ = doReq(http.MethodPost, "/api/v1/collections/"+colID.String()+"/poems", alice.Token, map[string]any{"poemId": racePoem.ID.String()})
			}()
		}
		close(start)
		wg.Wait()

		var storedCount, actualRows int
		_ = pool.QueryRow(ctx, `SELECT poems_count FROM collections WHERE id = $1`, colID).Scan(&storedCount)
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM collection_poems WHERE collection_id = $1`, colID).Scan(&actualRows)
		if storedCount != 3 || actualRows != 3 {
			t.Fatalf("after parallel adds: storedCount=%d actualRows=%d, want 3 and 3", storedCount, actualRows)
		}

		// Suspended owner hides collection & profile list -> 404.
		if _, err := pool.Exec(ctx, `UPDATE users SET status = 'suspended' WHERE id = $1`, alice.ID); err != nil {
			t.Fatalf("suspend alice: %v", err)
		}
		if rr := doReq(http.MethodGet, "/api/v1/collections/"+colID.String(), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("suspended owner collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodGet, fmt.Sprintf("/api/v1/users/%s/collections", alice.Username), "", nil); rr.Code != http.StatusNotFound {
			t.Fatalf("suspended owner list = %d, want 404", rr.Code)
		}
		// F-05 / F-12: suspended owner's public collection and published poem mutations by non-owner return 404 (never 403).
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+colID.String(), carol.Token, map[string]any{"name": "Probe"}); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner PATCH suspended collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+colID.String(), carol.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner DELETE suspended collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodPatch, "/api/v1/poems/"+alicePub.ID.String(), carol.Token, map[string]any{"title": "Probe"}); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner PATCH suspended author poem = %d, want 404", rr.Code)
		}
		// Reactivate alice and clear blocks for subsequent hardening tests.
		if _, err := pool.Exec(ctx, `UPDATE users SET status = 'active' WHERE id = $1`, alice.ID); err != nil {
			t.Fatalf("reactivate alice: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM blocks`); err != nil {
			t.Fatalf("clear blocks: %v", err)
		}
	})

	t.Run("F-05 private and blocked collection mutations return 404", func(t *testing.T) {
		isPriv := false
		privCol := createCollection(alice.Token, "Secret Notes", "Private", &isPriv)
		pubCol := createCollection(alice.Token, "Public Chapbook", "Visible", nil)
		bobPub := createPoem(bob.Token, "Bob Verse", "Lines written by bob\nFor mutation probing", "en", nil, true)

		// Non-owner mutations on private collection -> 404 NOT_FOUND (no existence leak).
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+privCol.ID.String(), bob.Token, map[string]any{"name": "Hijack"}); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner PATCH private collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+privCol.ID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner DELETE private collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+privCol.ID.String()+"/poems", bob.Token, map[string]any{"poemId": bobPub.ID.String()}); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner POST poem to private collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/collections/%s/poems/%s", privCol.ID, bobPub.ID), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("non-owner DELETE poem from private collection = %d, want 404", rr.Code)
		}

		// Bidirectional block between bob and alice -> mutations on alice's public collection also return 404.
		if _, err := pool.Exec(ctx, `INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $2)`, alice.ID, bob.ID); err != nil {
			t.Fatalf("seed alice->bob block: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM blocks WHERE blocker_id = $1 AND blocked_id = $2`, alice.ID, bob.ID)
		})
		if rr := doReq(http.MethodPatch, "/api/v1/collections/"+pubCol.ID.String(), bob.Token, map[string]any{"name": "Blocked"}); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked PATCH public collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, "/api/v1/collections/"+pubCol.ID.String(), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked DELETE public collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+pubCol.ID.String()+"/poems", bob.Token, map[string]any{"poemId": bobPub.ID.String()}); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked POST poem to public collection = %d, want 404", rr.Code)
		}
		if rr := doReq(http.MethodDelete, fmt.Sprintf("/api/v1/collections/%s/poems/%s", pubCol.ID, bobPub.ID), bob.Token, nil); rr.Code != http.StatusNotFound {
			t.Fatalf("blocked DELETE poem from public collection = %d, want 404", rr.Code)
		}
	})

	t.Run("F-04 concurrent DeletePoem vs AddPoemToCollection and RemovePoemFromCollection", func(t *testing.T) {
		raceAuthorA := createUser("f04_author_a", true, "en")
		raceAuthorB := createUser("f04_author_b", true, "en")
		bobCol := createCollection(bob.Token, "Race Chapbook", "Lock order check", nil)
		sentinel := createPoem(bob.Token, "Sentinel Verse", "Remains in collection\nTo catch double decrements", "en", nil, true)
		if rr := doReq(http.MethodPost, "/api/v1/collections/"+bobCol.ID.String()+"/poems", bob.Token, map[string]any{"poemId": sentinel.ID.String()}); rr.Code != http.StatusOK {
			t.Fatalf("add sentinel poem = %d %s", rr.Code, rr.Body.String())
		}

		// Case A: concurrent DeletePoem vs AddPoemToCollection.
		for iter := 0; iter < 6; iter++ {
			target := createPoem(raceAuthorA.Token, fmt.Sprintf("Race Add Target %d", iter), "Concurrent add and delete\nMust never deadlock or drift", "en", nil, true)
			start := make(chan struct{})
			var wg sync.WaitGroup
			var delCode, addCode int

			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				delCode = doReq(http.MethodDelete, "/api/v1/poems/"+target.ID.String(), raceAuthorA.Token, nil).Code
			}()
			go func() {
				defer wg.Done()
				<-start
				addCode = doReq(http.MethodPost, "/api/v1/collections/"+bobCol.ID.String()+"/poems", bob.Token, map[string]any{"poemId": target.ID.String()}).Code
			}()
			close(start)
			wg.Wait()

			if delCode != http.StatusNoContent {
				t.Fatalf("add-race iter %d DeletePoem = %d, want 204", iter, delCode)
			}
			if addCode != http.StatusOK && addCode != http.StatusNotFound {
				t.Fatalf("add-race iter %d AddPoemToCollection = %d, want 200 or 404", iter, addCode)
			}

			var storedCount, actualRows int
			if err := pool.QueryRow(ctx, `SELECT poems_count FROM collections WHERE id = $1`, bobCol.ID).Scan(&storedCount); err != nil {
				t.Fatalf("add-race iter %d query poems_count: %v", iter, err)
			}
			if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM collection_poems WHERE collection_id = $1`, bobCol.ID).Scan(&actualRows); err != nil {
				t.Fatalf("add-race iter %d count rows: %v", iter, err)
			}
			if storedCount != 1 || actualRows != 1 {
				t.Fatalf("add-race iter %d count drift: storedCount=%d actualRows=%d, want 1 and 1", iter, storedCount, actualRows)
			}
		}

		// Case B: concurrent DeletePoem vs RemovePoemFromCollection.
		for iter := 0; iter < 6; iter++ {
			target := createPoem(raceAuthorB.Token, fmt.Sprintf("Race Remove Target %d", iter), "Concurrent remove and delete\nMust never deadlock or double decrement", "en", nil, true)
			if rr := doReq(http.MethodPost, "/api/v1/collections/"+bobCol.ID.String()+"/poems", bob.Token, map[string]any{"poemId": target.ID.String()}); rr.Code != http.StatusOK {
				t.Fatalf("remove-race iter %d seed add = %d %s", iter, rr.Code, rr.Body.String())
			}

			start := make(chan struct{})
			var wg sync.WaitGroup
			var delCode, remCode int

			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				delCode = doReq(http.MethodDelete, "/api/v1/poems/"+target.ID.String(), raceAuthorB.Token, nil).Code
			}()
			go func() {
				defer wg.Done()
				<-start
				remCode = doReq(http.MethodDelete, fmt.Sprintf("/api/v1/collections/%s/poems/%s", bobCol.ID, target.ID), bob.Token, nil).Code
			}()
			close(start)
			wg.Wait()

			if delCode != http.StatusNoContent {
				t.Fatalf("remove-race iter %d DeletePoem = %d, want 204", iter, delCode)
			}
			if remCode != http.StatusOK {
				t.Fatalf("remove-race iter %d RemovePoemFromCollection = %d, want 200", iter, remCode)
			}

			var storedCount, actualRows int
			if err := pool.QueryRow(ctx, `SELECT poems_count FROM collections WHERE id = $1`, bobCol.ID).Scan(&storedCount); err != nil {
				t.Fatalf("remove-race iter %d query poems_count: %v", iter, err)
			}
			if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM collection_poems WHERE collection_id = $1`, bobCol.ID).Scan(&actualRows); err != nil {
				t.Fatalf("remove-race iter %d count rows: %v", iter, err)
			}
			if storedCount != 1 || actualRows != 1 {
				t.Fatalf("remove-race iter %d count drift: storedCount=%d actualRows=%d, want 1 and 1", iter, storedCount, actualRows)
			}
		}
	})
}
