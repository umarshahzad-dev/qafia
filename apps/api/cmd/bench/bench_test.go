package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func TestTokensRefusesProductionAndShortSecret(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{
			name: "production lowercase refused",
			args: []string{"tokens", "--db", "postgres://localhost/test"},
			env: map[string]string{
				"APP_ENV":           "production",
				"JWT_ACCESS_SECRET": "dev-only-change-me-32-byte-secret-key",
			},
			wantErr: "APP_ENV=production",
		},
		{
			name: "production mixed case refused",
			args: []string{"tokens", "--db", "postgres://localhost/test"},
			env: map[string]string{
				"APP_ENV":           "Production",
				"JWT_ACCESS_SECRET": "dev-only-change-me-32-byte-secret-key",
			},
			wantErr: "APP_ENV=production",
		},
		{
			name: "short jwt secret refused",
			args: []string{"tokens", "--db", "postgres://localhost/test"},
			env: map[string]string{
				"APP_ENV":           "development",
				"JWT_ACCESS_SECRET": "too-short",
			},
			wantErr: "JWT_ACCESS_SECRET",
		},
		{
			name: "invalid subcommand",
			args: []string{"unknown"},
			env: map[string]string{
				"APP_ENV": "development",
			},
			wantErr: "unknown subcommand",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tc.env[k] }
			var stdout, logs bytes.Buffer
			err := run(context.Background(), tc.args, getenv, &stdout, platform.NewLogger(&logs))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestParseExplainPlanAndSeqScanDetection(t *testing.T) {
	t.Parallel()

	cleanPlan := []string{
		"Limit  (cost=120.10..121.00 rows=21 width=20) (actual time=8.451..8.512 rows=21 loops=1)",
		"  Buffers: shared hit=412 read=3",
		"  ->  Sort  (cost=120.10..125.00 rows=1960 width=20) (actual time=8.449..8.460 rows=21 loops=1)",
		"        ->  Hash Left Join  (cost=12.00..98.00 rows=1960 width=20) (actual time=0.220..6.100 rows=1960 loops=1)",
		"              ->  Index Scan using idx_poems_published_recent on poems p  (cost=0.42..80.00 rows=1960 width=16) (actual time=0.041..3.120 rows=1960 loops=1)",
		"                    Buffers: shared hit=390 read=3",
		"              ->  Index Only Scan using follows_pkey on follows f  (cost=0.29..4.50 rows=10 width=16) (actual time=0.015..0.025 rows=10 loops=1)",
		"Planning Time: 1.425 ms",
		"Execution Time: 8.615 ms",
	}

	stats, err := parseExplainPlan(cleanPlan)
	if err != nil {
		t.Fatalf("parseExplainPlan(cleanPlan): %v", err)
	}
	if stats.PlanningTimeMs != 1.425 {
		t.Fatalf("PlanningTimeMs = %v, want 1.425", stats.PlanningTimeMs)
	}
	if stats.ExecutionTimeMs != 8.615 {
		t.Fatalf("ExecutionTimeMs = %v, want 8.615", stats.ExecutionTimeMs)
	}
	if stats.SharedHit != 412 || stats.SharedRead != 3 {
		t.Fatalf("buffers = hit:%d read:%d, want 412/3", stats.SharedHit, stats.SharedRead)
	}
	if len(stats.SeqScanTables) != 0 {
		t.Fatalf("SeqScanTables = %v, want empty", stats.SeqScanTables)
	}
	if bad := findDisallowedSeqScans(stats.SeqScanTables); len(bad) != 0 {
		t.Fatalf("disallowed = %v, want empty", bad)
	}

	seqPlan := []string{
		"Limit  (cost=0.00..2500.00 rows=21 width=20) (actual time=22.100..44.320 rows=21 loops=1)",
		"  Buffers: shared hit=1200 read=50",
		"  ->  Parallel Seq Scan on public.poems p  (cost=0.00..2400.00 rows=40000 width=20) (actual time=0.100..30.000 rows=40000 loops=1)",
		"  ->  Seq Scan on blocks b  (cost=0.00..15.00 rows=10 width=16) (actual time=0.010..0.020 rows=10 loops=1)",
		"  ->  Seq Scan on languages l  (cost=0.00..1.05 rows=5 width=8) (actual time=0.003..0.004 rows=5 loops=1)",
		"Planning Time: 0.750 ms",
		"Execution Time: 44.500 ms",
	}

	seqStats, err := parseExplainPlan(seqPlan)
	if err != nil {
		t.Fatalf("parseExplainPlan(seqPlan): %v", err)
	}
	if !slices.Equal(seqStats.SeqScanTables, []string{"poems", "blocks", "languages"}) {
		t.Fatalf("SeqScanTables = %v, want [poems blocks languages]", seqStats.SeqScanTables)
	}
	if bad := findDisallowedSeqScans(seqStats.SeqScanTables); !slices.Equal(bad, []string{"poems", "blocks"}) {
		t.Fatalf("disallowed = %v, want [poems blocks]", bad)
	}
}

func TestBenchTokensAndExplainTestcontainer(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping testcontainers integration test in short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_bench_test"),
		postgres.WithUsername("qafia"),
		postgres.WithPassword("qafia"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	defer func() {
		_ = testcontainers.TerminateContainer(pgContainer)
	}()

	dbURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect pool: %v", err)
	}
	defer pool.Close()

	seedSmallBenchDB(ctx, t, pool)

	secret := "test-only-bench-jwt-secret-32-bytes-min"
	outFile := filepath.Join(t.TempDir(), "tokens.json")
	getenv := func(k string) string {
		switch k {
		case "APP_ENV":
			return "development"
		case "DATABASE_URL":
			return dbURL
		case "JWT_ACCESS_SECRET":
			return secret
		default:
			return ""
		}
	}

	var tokenOut, tokenLogs bytes.Buffer
	if err := run(ctx, []string{"tokens", "--count", "10", "--out", outFile}, getenv, &tokenOut, platform.NewLogger(&tokenLogs)); err != nil {
		t.Fatalf("run tokens: %v", err)
	}
	if strings.Contains(tokenOut.String(), secret) || strings.Contains(tokenLogs.String(), secret) {
		t.Fatal("output or logs leaked JWT_ACCESS_SECRET")
	}

	raw, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read tokens file: %v", err)
	}
	var entries []tokenEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("unmarshal tokens file: %v", err)
	}
	if len(entries) != 10 {
		t.Fatalf("len(entries) = %d, want 10", len(entries))
	}

	langCounts := make(map[string]int)
	now := time.Now().UTC()
	for _, entry := range entries {
		if entry.Token == "" || entry.UserID == uuid.Nil || entry.Username == "" {
			t.Fatalf("invalid token entry: %+v", entry)
		}
		if strings.Contains(tokenLogs.String(), entry.Token) {
			t.Fatal("logs leaked raw JWT")
		}
		parsed, err := auth.ParseAccessToken(secret, entry.Token, now)
		if err != nil {
			t.Fatalf("ParseAccessToken(%s): %v", entry.Username, err)
		}
		if parsed.UserID != entry.UserID {
			t.Fatalf("parsed UserID = %s, want %s", parsed.UserID, entry.UserID)
		}
		langCounts[entry.PrimaryLanguage]++
	}
	for _, lang := range []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR} {
		if langCounts[lang] != 2 {
			t.Fatalf("langCounts[%s] = %d, want 2", lang, langCounts[lang])
		}
	}

	var explainOut, explainLogs bytes.Buffer
	if err := run(ctx, []string{"explain", "--min-poems", "10", "--enforce-plans=false"}, getenv, &explainOut, platform.NewLogger(&explainLogs)); err != nil {
		t.Fatalf("run explain: %v", err)
	}
	outStr := explainOut.String()
	for _, expected := range []string{
		"For You (hot page 1)",
		"For You (hot page 2 cursor)",
		"SearchPoems (tr İ/ı)",
		"SearchPoems (ar diacritics)",
		"SearchUsers (prefix/trgm)",
		"FollowingFeed (info)",
	} {
		if !strings.Contains(outStr, expected) {
			t.Fatalf("explain output missing %q:\n%s", expected, outStr)
		}
	}

	// Verify --min-poems gate fails when row count is below threshold.
	err = run(ctx, []string{"explain", "--min-poems", "99999"}, getenv, &explainOut, platform.NewLogger(&explainLogs))
	if err == nil || !strings.Contains(err.Error(), "--min-poems") {
		t.Fatalf("expected --min-poems error, got: %v", err)
	}
}

func seedSmallBenchDB(ctx context.Context, t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	langs := []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR}
	now := time.Now().UTC().Truncate(time.Second)
	userIDs := make([]uuid.UUID, 0, 10)

	for i := 0; i < 10; i++ {
		uid := uuid.Must(uuid.NewV7())
		userIDs = append(userIDs, uid)
		lang := langs[i%len(langs)]
		username := "bench_user_" + string(rune('a'+i))
		_, err := pool.Exec(ctx, `
INSERT INTO users (
    id, email, username, display_name, password_hash,
    role, status, email_verified, age_confirmed_at, terms_accepted_at,
    primary_language, selected_languages, following_count, poems_count
) VALUES ($1, $2, $3, $4, $5, 'user', 'active', TRUE, $6, $6, $7, $8, $9, 2)
`, uid, username+"@qafia.local", username, "Clara "+username, "hash", now, lang, []string{lang}, 10-i)
		if err != nil {
			t.Fatalf("insert user %d: %v", i, err)
		}
	}

	_, err := pool.Exec(ctx, `INSERT INTO follows (follower_id, following_id) VALUES ($1, $2)`, userIDs[0], userIDs[1])
	if err != nil {
		t.Fatalf("insert follow: %v", err)
	}

	sampleBodies := map[string]string{
		textnorm.LangEN: "The silver lantern sways beside the quiet harbor.",
		textnorm.LangUR: "شام کے سائے میں اب بھی چراغ جلتا ہے اور دل سنبھلتا ہے۔",
		textnorm.LangTR: "İstanbul sokaklarında ılık bir yağmur yağar ve ışık parlar.",
		textnorm.LangBN: "নদীর পাড়ে নীরব সন্ধ্যায় বর্ষা নামে ধীরে ধীরে।",
		textnorm.LangAR: "أشرق النور في سماء القصيدة وهطل المطر على المدينة.",
	}

	for i := 0; i < 15; i++ {
		pid := uuid.Must(uuid.NewV7())
		lang := langs[i%len(langs)]
		authorID := userIDs[i%len(userIDs)]
		body := sampleBodies[lang]
		norm := textnorm.NormalizeSearch(lang, "Title "+lang+" "+body)
		pubAt := now.Add(-time.Duration(i+1) * time.Hour)
		_, err := pool.Exec(ctx, `
INSERT INTO poems (
    id, author_id, title, content, language, status, is_hidden, search_text, published_at
) VALUES ($1, $2, $3, $4, $5, 'published', FALSE, $6, $7)
`, pid, authorID, "Title "+lang, body, lang, norm, pubAt)
		if err != nil {
			t.Fatalf("insert poem %d: %v", i, err)
		}
	}
}
