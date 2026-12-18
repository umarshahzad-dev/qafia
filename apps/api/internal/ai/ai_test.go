package ai_test

import (
	"bufio"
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
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/ai"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef-qafia-ai-test"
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

type fakeAIProvider struct {
	mu           sync.Mutex
	analyzeCalls int
	genCalls     int
	analyzeFn    func(ctx context.Context, req ai.AnalysisRequest) (ai.AnalysisResult, ai.TokenUsage, error)
	generateFn   func(ctx context.Context, req ai.GenerateRequest) (ai.GeneratedDraftDTO, ai.TokenUsage, error)
}

func (f *fakeAIProvider) AnalyzePoem(ctx context.Context, req ai.AnalysisRequest) (ai.AnalysisResult, ai.TokenUsage, error) {
	f.mu.Lock()
	f.analyzeCalls++
	fn := f.analyzeFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ai.AnalysisResult{
		Form:          "Lyric",
		Style:         "Pastoral",
		Themes:        []string{"solitude", "memory"},
		RhymeScheme:   "AABB",
		Meter:         "Iambic tetrameter",
		StanzaPattern: "2 couplets",
		Insights:      "Reflects on quiet dawn light across weathered stone.",
	}, ai.TokenUsage{PromptTokens: 110, CompletionTokens: 55}, nil
}

func (f *fakeAIProvider) GeneratePoem(ctx context.Context, req ai.GenerateRequest) (ai.GeneratedDraftDTO, ai.TokenUsage, error) {
	f.mu.Lock()
	f.genCalls++
	fn := f.generateFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return ai.GeneratedDraftDTO{
		Title:    "Cobblestone Rain",
		Content:  "The autumn rain falls soft upon the street,\nWhere silver puddles mirror passing feet.",
		Language: req.Language,
	}, ai.TokenUsage{PromptTokens: 80, CompletionTokens: 42}, nil
}

func (f *fakeAIProvider) calls() (analyze int, generate int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.analyzeCalls, f.genCalls
}

func TestAIPipelineIntegration(t *testing.T) {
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

	dsn, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, dsn)
	if err != nil {
		t.Fatalf("new db pool: %v", err)
	}
	t.Cleanup(pool.Close)

	redisClient, err := platform.NewRedisClient(ctx, redisURL)
	if err != nil {
		t.Fatalf("new redis client: %v", err)
	}
	t.Cleanup(func() {
		_ = redisClient.Close()
	})

	enqueuer, err := platform.NewAsynqEnqueuer(redisURL)
	if err != nil {
		t.Fatalf("new asynq enqueuer: %v", err)
	}
	t.Cleanup(func() {
		_ = enqueuer.Close()
	})

	queries := db.New(pool)
	logger := platform.NewLogger(nil)
	rateLimiter := platform.NewRateLimiter(redisClient, logger)
	sseBroker := platform.NewSSEBroker(redisClient, logger).WithHeartbeat(200 * time.Millisecond)

	authSvc := auth.NewService(pool, queries, testJWTSecret, noopEnqueuer{}, logger)
	usersSvc := users.NewService(pool, queries, nil, noopEnqueuer{}, testS3PublicBaseURL, logger)
	poemsSvc := poems.NewService(pool, queries, rateLimiter, testS3PublicBaseURL, logger)
	socialSvc := social.NewService(pool, queries, testS3PublicBaseURL, logger)
	notifSvc := notifications.NewService(queries, redisClient, sseBroker, testS3PublicBaseURL, logger)
	socialSvc.WithEmitter(notifSvc)

	nowMu := sync.Mutex{}
	baseDay := time.Now().UTC().Truncate(24 * time.Hour)
	currentTime := baseDay.Add(12 * time.Hour)
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return currentTime
	}
	setClock := func(ts time.Time) {
		nowMu.Lock()
		currentTime = ts
		nowMu.Unlock()
	}

	aiSvc := ai.NewService(pool, queries, redisClient, enqueuer, "gemini-2.5-flash", logger)
	aiSvc.WithClock(clock)

	provider := &fakeAIProvider{}
	worker := ai.NewWorker(pool, queries, provider, sseBroker, notifSvc, logger)

	cfg := platform.Config{
		AppEnv:          "development",
		APIPort:         "8080",
		AppBaseURL:      testOrigin,
		AllowedOrigins:  []string{testOrigin},
		CookieSecure:    false,
		DatabaseURL:     dsn,
		RedisURL:        redisURL,
		JWTAccessSecret: testJWTSecret,
		S3PublicBaseURL: testS3PublicBaseURL,
		MailProvider:    "smtp",
		SMTPAddr:        "localhost:1025",
		MailFrom:        "Qafia <no-reply@qafia.local>",
		GeminiModel:     "gemini-2.5-flash",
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
			ai.RegisterRoutes(v1, aiSvc, authSvc, rateLimiter)
		},
		RegisterRawV1: func(r chi.Router) {
			notifications.RegisterRawRoutes(r, sseBroker)
		},
	})

	httpSrv := httptest.NewServer(router)
	t.Cleanup(httpSrv.Close)

	registerVerified := func(username, email string) (uuid.UUID, string) {
		rr := doJSONReq(t, router, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
			"username":          username,
			"email":             email,
			"password":          testPassword,
			"displayName":       strings.ToUpper(username),
			"primaryLanguage":   "en",
			"selectedLanguages": []string{"en"},
			"ageConfirmed":      true,
			"termsAccepted":     true,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("register %s status = %d, body = %s", username, rr.Code, rr.Body.String())
		}
		var regOut struct {
			Data struct {
				User struct {
					ID uuid.UUID `json:"id"`
				} `json:"user"`
				AccessToken string `json:"accessToken"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &regOut); err != nil {
			t.Fatalf("decode register: %v", err)
		}
		if _, err := pool.Exec(ctx, `UPDATE users SET email_verified = TRUE WHERE id = $1`, regOut.Data.User.ID); err != nil {
			t.Fatalf("verify user %s: %v", username, err)
		}
		loginRR := doJSONReq(t, router, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
			"email":    email,
			"password": testPassword,
		})
		if loginRR.Code != http.StatusOK {
			t.Fatalf("login %s status = %d, body = %s", username, loginRR.Code, loginRR.Body.String())
		}
		var loginOut struct {
			Data struct {
				AccessToken string `json:"accessToken"`
			} `json:"data"`
		}
		if err := json.Unmarshal(loginRR.Body.Bytes(), &loginOut); err != nil {
			t.Fatalf("decode login: %v", err)
		}
		return regOut.Data.User.ID, loginOut.Data.AccessToken
	}

	aliceID, aliceToken := registerVerified("alice_ai", "alice-ai@example.com")
	bobID, bobToken := registerVerified("bob_ai", "bob-ai@example.com")
	carolID, carolToken := registerVerified("carol_ai", "carol-ai@example.com")
	unverRR := doJSONReq(t, router, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"username":          "unverified_ai",
		"email":             "unverified-ai@example.com",
		"password":          testPassword,
		"displayName":       "Unverified",
		"primaryLanguage":   "en",
		"selectedLanguages": []string{"en"},
		"ageConfirmed":      true,
		"termsAccepted":     true,
	})
	if unverRR.Code != http.StatusCreated {
		t.Fatalf("register unverified: %d", unverRR.Code)
	}
	var unverOut struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(unverRR.Body.Bytes(), &unverOut)
	unverToken := unverOut.Data.AccessToken

	// Create Alice's published poem, Alice's draft poem, and Alice's hidden published poem.
	createPoem := func(token, title, content string, publish bool) uuid.UUID {
		rr := doJSONReq(t, router, http.MethodPost, "/api/v1/poems", token, map[string]any{
			"title":    title,
			"content":  content,
			"language": "en",
			"publish":  publish,
		})
		if rr.Code != http.StatusCreated {
			t.Fatalf("create poem status = %d, body = %s", rr.Code, rr.Body.String())
		}
		var out struct {
			Data struct {
				ID uuid.UUID `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return out.Data.ID
	}

	alicePubID := createPoem(aliceToken, "Morning Stone", "The morning light falls softly on the hill,\nAnd every sleeping river turns to still.", true)
	aliceDraftID := createPoem(aliceToken, "Draft Notes", "Unfinished verses waiting in the night,\nBefore the quiet dawn brings clearer sight.", false)
	aliceHiddenID := createPoem(aliceToken, "Hidden Verse", "A verse that moderation set aside,\nBeneath the quiet shadow where it hides.", true)
	if _, err := pool.Exec(ctx, `UPDATE poems SET is_hidden = TRUE WHERE id = $1`, aliceHiddenID); err != nil {
		t.Fatalf("hide poem: %v", err)
	}

	t.Run("auth and visibility IDOR guards", func(t *testing.T) {
		unauthRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", alicePubID), "", nil)
		assertErrorCode(t, unauthRR, http.StatusUnauthorized, platform.CodeUnauthenticated)

		unverRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", alicePubID), unverToken, nil)
		assertErrorCode(t, unverRR, http.StatusForbidden, platform.CodeEmailNotVerified)

		missingRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", uuid.New()), bobToken, nil)
		assertErrorCode(t, missingRR, http.StatusNotFound, platform.CodeNotFound)

		draftRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", aliceDraftID), bobToken, nil)
		assertErrorCode(t, draftRR, http.StatusNotFound, platform.CodeNotFound)

		hiddenRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", aliceHiddenID), bobToken, nil)
		assertErrorCode(t, hiddenRR, http.StatusNotFound, platform.CodeNotFound)

		// Bidirectional block between Alice and Carol hides Alice's published poem from Carol.
		blockRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/users/%s/block", carolID), aliceToken, nil)
		if blockRR.Code != http.StatusOK {
			t.Fatalf("block carol: %d", blockRR.Code)
		}
		blockedRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", alicePubID), carolToken, nil)
		assertErrorCode(t, blockedRR, http.StatusNotFound, platform.CodeNotFound)
		// Unblock Carol so Carol can run independent quota tests later.
		unblockRR := doJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/v1/users/%s/block", carolID), aliceToken, nil)
		if unblockRR.Code != http.StatusOK {
			t.Fatalf("unblock carol: %d", unblockRR.Code)
		}
	})

	t.Run("202 enqueue, concurrent 409 lock, worker completion, SSE, notification, 200 cache hit, and stale re-analysis", func(t *testing.T) {
		// Connect Alice to live SSE stream before running worker.
		ticketRR := doJSONReq(t, router, http.MethodPost, "/api/v1/events/ticket", aliceToken, nil)
		if ticketRR.Code != http.StatusCreated {
			t.Fatalf("ticket status = %d", ticketRR.Code)
		}
		var ticketOut struct {
			Data struct {
				Ticket string `json:"ticket"`
			} `json:"data"`
		}
		_ = json.Unmarshal(ticketRR.Body.Bytes(), &ticketOut)

		sseCtx, sseCancel := context.WithCancel(ctx)
		defer sseCancel()
		sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, httpSrv.URL+"/api/v1/events/stream?ticket="+ticketOut.Data.Ticket, nil)
		sseResp, err := http.DefaultClient.Do(sseReq)
		if err != nil {
			t.Fatalf("open SSE stream: %v", err)
		}
		defer func() {
			_ = sseResp.Body.Close()
		}()

		sseLines := make(chan string, 64)
		sseScanErr := make(chan error, 1)
		go func() {
			defer close(sseLines)
			scanner := bufio.NewScanner(sseResp.Body)
			for scanner.Scan() {
				sseLines <- scanner.Text()
			}
			sseScanErr <- scanner.Err()
		}()
		t.Cleanup(func() {
			select {
			case scanErr := <-sseScanErr:
				if scanErr != nil && sseCtx.Err() == nil && !errors.Is(scanErr, http.ErrBodyReadAfterClose) {
					t.Logf("SSE scanner ended: %v", scanErr)
				}
			default:
			}
		})

		// Wait for `: connected` line so subscription is active.
		select {
		case line := <-sseLines:
			if !strings.Contains(line, ": connected") {
				t.Fatalf("first SSE line = %q, want : connected", line)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SSE connected comment")
		}

		// Concurrent burst on Alice's draft poem: exactly 1 succeeds (202), rest get 409 AI_JOB_IN_PROGRESS.
		const burst = 5
		results := make(chan *httptest.ResponseRecorder, burst)
		startGate := make(chan struct{})
		for range burst {
			go func() {
				<-startGate
				results <- doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", aliceDraftID), aliceToken, nil)
			}()
		}
		close(startGate)

		var queuedJobID uuid.UUID
		var acceptedCount, conflictCount int
		for range burst {
			rr := <-results
			switch rr.Code {
			case http.StatusAccepted:
				acceptedCount++
				var out struct {
					Data ai.PoemAnalysisResponseDTO `json:"data"`
				}
				if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
					t.Fatalf("decode 202 response: %v", err)
				}
				if out.Data.Cached || out.Data.Job == nil || out.Data.Job.Status != "queued" {
					t.Fatalf("unexpected 202 payload: %+v", out.Data)
				}
				queuedJobID = out.Data.Job.ID
			case http.StatusConflict:
				conflictCount++
				assertErrorCode(t, rr, http.StatusConflict, platform.CodeAIJobInProgress)
			default:
				t.Fatalf("unexpected burst status %d body=%s", rr.Code, rr.Body.String())
			}
		}
		if acceptedCount != 1 || conflictCount != burst-1 {
			t.Fatalf("accepted=%d conflict=%d, want 1 and %d", acceptedCount, conflictCount, burst-1)
		}

		// Also verify POST /ai/generate is blocked with 409 while Alice has an active job.
		genConflictRR := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", aliceToken, map[string]any{
			"topic":    "river at dusk",
			"language": "en",
		})
		assertErrorCode(t, genConflictRR, http.StatusConflict, platform.CodeAIJobInProgress)

		// IDOR check: Bob cannot poll Alice's job (404 NOT_FOUND).
		bobPollRR := doJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/v1/ai/jobs/%s", queuedJobID), bobToken, nil)
		assertErrorCode(t, bobPollRR, http.StatusNotFound, platform.CodeNotFound)

		// Execute Alice's analysis job in worker.
		if err := worker.HandleAnalysisTask(ctx, queuedJobID); err != nil {
			t.Fatalf("HandleAnalysisTask: %v", err)
		}

		// Expect both SSE `ai_job_completed` and `notification` frames.
		var sawAIEvent, sawNotifEvent bool
		deadline := time.After(5 * time.Second)
		var curEvent string
		for !sawAIEvent || !sawNotifEvent {
			select {
			case line, ok := <-sseLines:
				if !ok {
					t.Fatal("SSE stream closed unexpectedly")
				}
				if strings.HasPrefix(line, "event: ") {
					curEvent = strings.TrimPrefix(line, "event: ")
				} else if strings.HasPrefix(line, "data: ") {
					data := strings.TrimPrefix(line, "data: ")
					switch curEvent {
					case "ai_job_completed":
						var ev ai.JobCompletedEventPayload
						if err := json.Unmarshal([]byte(data), &ev); err != nil {
							t.Fatalf("decode ai_job_completed SSE: %v", err)
						}
						if ev.JobID == queuedJobID && ev.JobType == "analysis" && ev.Status == "completed" && ev.PoemID != nil && *ev.PoemID == aliceDraftID {
							sawAIEvent = true
						}
					case "notification":
						var ev notifications.NotificationDTO
						if err := json.Unmarshal([]byte(data), &ev); err != nil {
							t.Fatalf("decode notification SSE: %v", err)
						}
						if ev.Type == "ai_job_completed" && ev.TargetType == "ai_job" && ev.TargetID == queuedJobID && ev.Actor == nil {
							sawNotifEvent = true
						}
					}
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SSE events (ai=%v notif=%v)", sawAIEvent, sawNotifEvent)
			}
		}

		// Alice polls completed job.
		pollRR := doJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/v1/ai/jobs/%s", queuedJobID), aliceToken, nil)
		if pollRR.Code != http.StatusOK {
			t.Fatalf("poll job status = %d, body = %s", pollRR.Code, pollRR.Body.String())
		}
		var pollOut struct {
			Data ai.JobDTO `json:"data"`
		}
		_ = json.Unmarshal(pollRR.Body.Bytes(), &pollOut)
		if pollOut.Data.Status != "completed" || pollOut.Data.Analysis == nil || pollOut.Data.Analysis.Form != "Lyric" {
			t.Fatalf("unexpected completed job DTO: %+v", pollOut.Data)
		}

		// Second request for Alice's draft returns 200 OK cached=true with 0 AI calls and 0 quota consumed.
		beforeCalls, _ := provider.calls()
		cachedRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", aliceDraftID), aliceToken, nil)
		if cachedRR.Code != http.StatusOK {
			t.Fatalf("cached analysis status = %d, want 200 (body=%s)", cachedRR.Code, cachedRR.Body.String())
		}
		var cachedOut struct {
			Data ai.PoemAnalysisResponseDTO `json:"data"`
		}
		_ = json.Unmarshal(cachedRR.Body.Bytes(), &cachedOut)
		if !cachedOut.Data.Cached || cachedOut.Data.Analysis == nil || cachedOut.Data.Analysis.IsStale {
			t.Fatalf("unexpected cached response: %+v", cachedOut.Data)
		}
		afterCalls, _ := provider.calls()
		if afterCalls != beforeCalls {
			t.Fatalf("expected 0 provider calls on cache hit, got %d -> %d", beforeCalls, afterCalls)
		}

		// Check Alice's quota via GET /ai/jobs: analysis used = 1 (cache hit consumed 0).
		listRR := doJSONReq(t, router, http.MethodGet, "/api/v1/ai/jobs", aliceToken, nil)
		if listRR.Code != http.StatusOK {
			t.Fatalf("list jobs status = %d", listRR.Code)
		}
		var listOut struct {
			Data  []ai.JobDTO        `json:"data"`
			Quota ai.QuotaSummaryDTO `json:"quota"`
		}
		_ = json.Unmarshal(listRR.Body.Bytes(), &listOut)
		if listOut.Quota.Analysis.Used != 1 || listOut.Quota.Analysis.Remaining != 9 {
			t.Fatalf("unexpected analysis quota after cache hit: %+v", listOut.Quota.Analysis)
		}

		// Editing Alice's draft marks poem_ai_analyses.is_stale = true, so next analysis call returns 202.
		editRR := doJSONReq(t, router, http.MethodPatch, fmt.Sprintf("/api/v1/poems/%s", aliceDraftID), aliceToken, map[string]any{
			"content": "Revised verses waiting in the night,\nNow silver dawn brings clearer morning light.",
		})
		if editRR.Code != http.StatusOK {
			t.Fatalf("patch poem status = %d, body = %s", editRR.Code, editRR.Body.String())
		}
		reAnalyzeRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", aliceDraftID), aliceToken, nil)
		if reAnalyzeRR.Code != http.StatusAccepted {
			t.Fatalf("stale re-analysis status = %d, want 202 (body=%s)", reAnalyzeRR.Code, reAnalyzeRR.Body.String())
		}
		var reOut struct {
			Data ai.PoemAnalysisResponseDTO `json:"data"`
		}
		_ = json.Unmarshal(reAnalyzeRR.Body.Bytes(), &reOut)
		if err := worker.HandleAnalysisTask(ctx, reOut.Data.Job.ID); err != nil {
			t.Fatalf("HandleAnalysisTask after edit: %v", err)
		}
	})

	t.Run("draft generation validation, execution, pagination, and daily quotas with Retry-After", func(t *testing.T) {
		badLengthRR := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", bobToken, map[string]any{
			"topic":    "valid poem topic",
			"language": "en",
			"length":   "epic",
		})
		assertErrorCode(t, badLengthRR, http.StatusUnprocessableEntity, platform.CodeValidationError)
		var lenErrEnv platform.ErrorResponse
		_ = json.Unmarshal(badLengthRR.Body.Bytes(), &lenErrEnv)
		if len(lenErrEnv.ErrorBody.Fields["length"]) == 0 {
			t.Fatalf("expected validation field for length, got %+v", lenErrEnv.ErrorBody.Fields)
		}

		badRR := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", bobToken, map[string]any{
			"topic":    "hi",
			"language": "xx",
			"length":   "medium",
		})
		assertErrorCode(t, badRR, http.StatusUnprocessableEntity, platform.CodeValidationError)
		var errEnv platform.ErrorResponse
		_ = json.Unmarshal(badRR.Body.Bytes(), &errEnv)
		if len(errEnv.ErrorBody.Fields["topic"]) == 0 || len(errEnv.ErrorBody.Fields["language"]) == 0 {
			t.Fatalf("expected validation fields for topic/language, got %+v", errEnv.ErrorBody.Fields)
		}

		// Run 5 generate jobs for Bob (5/day quota), verifying 6th returns 429 AI_QUOTA_EXCEEDED + Retry-After.
		var jobIDs []uuid.UUID
		for i := range ai.GenerateDailyLimit {
			rr := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", bobToken, map[string]any{
				"topic":    fmt.Sprintf("autumn rain scene %d", i+1),
				"language": "en",
				"style":    "lyric",
				"mood":     "reflective",
			})
			if rr.Code != http.StatusAccepted {
				t.Fatalf("generate %d status = %d, body = %s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data ai.JobDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			jobIDs = append(jobIDs, out.Data.ID)
			if err := worker.HandleGenerateTask(ctx, out.Data.ID); err != nil {
				t.Fatalf("HandleGenerateTask %d: %v", i+1, err)
			}
		}

		overGenRR := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", bobToken, map[string]any{
			"topic":    "sixth attempt today",
			"language": "en",
		})
		assertErrorCode(t, overGenRR, http.StatusTooManyRequests, platform.CodeAIQuotaExceeded)
		if overGenRR.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429 AI_QUOTA_EXCEEDED")
		}

		// Verify completed draft is readable on GET /ai/jobs/{id} and list pagination works.
		getDraftRR := doJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/v1/ai/jobs/%s", jobIDs[0]), bobToken, nil)
		if getDraftRR.Code != http.StatusOK {
			t.Fatalf("get draft job status = %d", getDraftRR.Code)
		}
		var draftOut struct {
			Data ai.JobDTO `json:"data"`
		}
		_ = json.Unmarshal(getDraftRR.Body.Bytes(), &draftOut)
		if draftOut.Data.Draft == nil || draftOut.Data.Draft.Title != "Cobblestone Rain" {
			t.Fatalf("unexpected draft DTO: %+v", draftOut.Data)
		}

		page1RR := doJSONReq(t, router, http.MethodGet, "/api/v1/ai/jobs?limit=2", bobToken, nil)
		if page1RR.Code != http.StatusOK {
			t.Fatalf("list page 1 status = %d", page1RR.Code)
		}
		var page1 struct {
			Data       []ai.JobDTO          `json:"data"`
			Quota      ai.QuotaSummaryDTO   `json:"quota"`
			Pagination platform.PaginationDTO `json:"pagination"`
		}
		_ = json.Unmarshal(page1RR.Body.Bytes(), &page1)
		if len(page1.Data) != 2 || !page1.Pagination.HasMore || page1.Pagination.NextCursor == "" {
			t.Fatalf("unexpected page1: len=%d pagination=%+v", len(page1.Data), page1.Pagination)
		}
		if page1.Quota.Generate.Used != 5 || page1.Quota.Generate.Remaining != 0 {
			t.Fatalf("unexpected generate quota summary: %+v", page1.Quota.Generate)
		}

		// Run 10 uncached analysis jobs for Carol (10/day quota), verifying 11th returns 429.
		for i := range ai.AnalysisDailyLimit {
			pID := createPoem(carolToken, fmt.Sprintf("Carol Poem %d", i+1), fmt.Sprintf("Line one for poem number %d,\nLine two beneath the evening sun.", i+1), false)
			rr := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", pID), carolToken, nil)
			if rr.Code != http.StatusAccepted {
				t.Fatalf("carol analysis %d status = %d, body = %s", i+1, rr.Code, rr.Body.String())
			}
			var out struct {
				Data ai.PoemAnalysisResponseDTO `json:"data"`
			}
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			if err := worker.HandleAnalysisTask(ctx, out.Data.Job.ID); err != nil {
				t.Fatalf("carol worker %d: %v", i+1, err)
			}
		}

		extraPoemID := createPoem(carolToken, "Carol Poem 11", "Eleventh poem under fading light,\nWaiting quietly for midnight.", false)
		overAnalysisRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", extraPoemID), carolToken, nil)
		assertErrorCode(t, overAnalysisRR, http.StatusTooManyRequests, platform.CodeAIQuotaExceeded)
		if overAnalysisRR.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429 analysis quota")
		}

		// Advance clock past UTC midnight -> quota resets.
		setClock(baseDay.Add(24*time.Hour + 5*time.Minute))
		resetAnalysisRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", extraPoemID), carolToken, nil)
		if resetAnalysisRR.Code != http.StatusAccepted {
			t.Fatalf("expected 202 after UTC midnight reset, got %d (%s)", resetAnalysisRR.Code, resetAnalysisRR.Body.String())
		}
		var resetOut struct {
			Data ai.PoemAnalysisResponseDTO `json:"data"`
		}
		_ = json.Unmarshal(resetAnalysisRR.Body.Bytes(), &resetOut)
		_ = worker.HandleAnalysisTask(ctx, resetOut.Data.Job.ID)
	})

	t.Run("fault injection retries and permanent failure mark failed status and emit SSE without leaking secrets", func(t *testing.T) {
		// Real GeminiProvider wired to failing httptest.Server (500) + real asynq.Server with MaxRetry(3) and fast RetryDelayFunc.
		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"raw internal trace secret-xyz"}`))
		}))
		defer failSrv.Close()

		badProvider := ai.NewGeminiProvider("super-secret-do-not-leak", "gemini-2.5-flash").WithBaseURL(failSrv.URL)
		faultWorker := ai.NewWorker(pool, queries, badProvider, sseBroker, notifSvc, logger)

		// Enqueue via real asynq server with 3 retries (short test backoff) to prove DLQ exhaustion marks status='failed'.
		opt, err := asynq.ParseRedisURI(redisURL)
		if err != nil {
			t.Fatalf("ParseRedisURI: %v", err)
		}
		doneFailed := make(chan uuid.UUID, 1)
		dlqSrv := asynq.NewServer(opt, asynq.Config{
			Concurrency:       2,
			TaskCheckInterval: 50 * time.Millisecond,
			RetryDelayFunc: func(_ int, _ error, _ *asynq.Task) time.Duration {
				return 50 * time.Millisecond
			},
		})
		mux := platform.NewWorkerMuxWithHandlers(testOrigin, nil, nil, platform.WorkerHandlers{
			AIAnalysisHandler: func(taskCtx context.Context, id uuid.UUID) error {
				err := faultWorker.HandleAnalysisTask(taskCtx, id)
				if err != nil {
					if r, ok := asynq.GetRetryCount(taskCtx); ok && r >= 3 {
						select {
						case doneFailed <- id:
						default:
						}
					}
				}
				return err
			},
			AIGenerateHandler: faultWorker.HandleGenerateTask,
		}, logger)
		if err := dlqSrv.Start(mux); err != nil {
			t.Fatalf("start asynq server: %v", err)
		}
		defer dlqSrv.Shutdown()

		failPoemID := createPoem(bobToken, "Fault Poem", "Testing upstream failures in the night,\nUntil the retries exhaust their flight.", true)
		submitRR := doJSONReq(t, router, http.MethodPost, fmt.Sprintf("/api/v1/poems/%s/ai-analysis", failPoemID), bobToken, nil)
		if submitRR.Code != http.StatusAccepted {
			t.Fatalf("submit fault poem status = %d, body = %s", submitRR.Code, submitRR.Body.String())
		}
		var subOut struct {
			Data ai.PoemAnalysisResponseDTO `json:"data"`
		}
		_ = json.Unmarshal(submitRR.Body.Bytes(), &subOut)
		failJobID := subOut.Data.Job.ID

		select {
		case gotID := <-doneFailed:
			if gotID != failJobID {
				t.Fatalf("doneFailed id = %s, want %s", gotID, failJobID)
			}
		case <-time.After(25 * time.Second):
			t.Fatal("timed out waiting for asynq 3 retries -> DLQ failure")
		}

		// Verify task was archived to asynq DLQ after 3 retries.
		inspector := asynq.NewInspector(opt)
		defer func() {
			_ = inspector.Close()
		}()
		var archivedCount int
		for range 20 {
			archived, archErr := inspector.ListArchivedTasks("default")
			if archErr == nil && len(archived) > 0 {
				archivedCount = len(archived)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if archivedCount == 0 {
			t.Fatal("expected failed AI task to be archived in asynq DLQ")
		}

		// Give asynq a brief moment to finish persisting FailAIJob before reading.
		var failedJob ai.JobDTO
		for range 20 {
			pollRR := doJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/v1/ai/jobs/%s", failJobID), bobToken, nil)
			var out struct {
				Data ai.JobDTO `json:"data"`
			}
			_ = json.Unmarshal(pollRR.Body.Bytes(), &out)
			if out.Data.Status == "failed" {
				failedJob = out.Data
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if failedJob.Status != "failed" || failedJob.ErrorCode == nil || *failedJob.ErrorCode != "AI_PROVIDER_UNAVAILABLE" || failedJob.CompletedAt == nil {
			t.Fatalf("expected failed job after retries exhausted, got %+v", failedJob)
		}
		if failedJob.ErrorMessage != nil && (strings.Contains(*failedJob.ErrorMessage, "secret-xyz") || strings.Contains(*failedJob.ErrorMessage, "super-secret-do-not-leak")) {
			t.Fatalf("error message leaked upstream/key details: %q", *failedJob.ErrorMessage)
		}

		var attempts int16
		if err := pool.QueryRow(ctx, `SELECT attempts FROM ai_jobs WHERE id = $1`, failJobID).Scan(&attempts); err != nil {
			t.Fatalf("query attempts: %v", err)
		}
		if attempts != 4 {
			t.Fatalf("attempts = %d, want 4 (1 initial + 3 retries)", attempts)
		}

		// Missing GEMINI_API_KEY fails immediately on first run with SkipRetry.
		noKeyWorker := ai.NewWorker(pool, queries, ai.NewGeminiProvider("", "gemini-2.5-flash"), sseBroker, notifSvc, logger)
		genRR := doJSONReq(t, router, http.MethodPost, "/api/v1/ai/generate", aliceIDToken(aliceToken), map[string]any{
			"topic":    "quiet winter morning",
			"language": "en",
		})
		if genRR.Code != http.StatusAccepted {
			t.Fatalf("submit no-key generate status = %d, body = %s", genRR.Code, genRR.Body.String())
		}
		var genOut struct {
			Data ai.JobDTO `json:"data"`
		}
		_ = json.Unmarshal(genRR.Body.Bytes(), &genOut)
		noKeyErr := noKeyWorker.HandleGenerateTask(ctx, genOut.Data.ID)
		if !errors.Is(noKeyErr, asynq.SkipRetry) {
			t.Fatalf("missing key error = %v, want SkipRetry", noKeyErr)
		}
		noKeyPoll := doJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/v1/ai/jobs/%s", genOut.Data.ID), aliceToken, nil)
		var noKeyDTO struct {
			Data ai.JobDTO `json:"data"`
		}
		_ = json.Unmarshal(noKeyPoll.Body.Bytes(), &noKeyDTO)
		if noKeyDTO.Data.Status != "failed" || noKeyDTO.Data.ErrorCode == nil || *noKeyDTO.Data.ErrorCode != "AI_PROVIDER_UNAVAILABLE" {
			t.Fatalf("expected permanent failed AI_PROVIDER_UNAVAILABLE, got %+v", noKeyDTO.Data)
		}
	})

	_ = aliceID
	_ = bobID
}

func aliceIDToken(tok string) string {
	return tok
}

func doJSONReq(t *testing.T, handler http.Handler, method, path, bearer string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func assertErrorCode(t *testing.T, rr *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rr.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%s)", rr.Code, wantStatus, rr.Body.String())
	}
	var env platform.ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope: %v (body=%s)", err, rr.Body.String())
	}
	if env.ErrorBody.Code != wantCode {
		t.Fatalf("error.code = %q, want %q (body=%s)", env.ErrorBody.Code, wantCode, rr.Body.String())
	}
}

var _ *pgxpool.Pool
var _ *redis.Client
