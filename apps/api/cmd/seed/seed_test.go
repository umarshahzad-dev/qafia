package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

func TestValidateSeedConfigAndProductionRefusal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "production env refused without reset",
			args:    []string{"--users", "10", "--poems", "20", "--db", "postgres://localhost/test"},
			env:     map[string]string{"APP_ENV": "production"},
			wantErr: "APP_ENV=production",
		},
		{
			name:    "production env refused with reset and mixed case",
			args:    []string{"--users", "10", "--poems", "20", "--reset", "--db", "postgres://localhost/test"},
			env:     map[string]string{"APP_ENV": "Production"},
			wantErr: "APP_ENV=production",
		},
		{
			name:    "users must be >= 1",
			args:    []string{"--users", "0", "--poems", "10", "--db", "postgres://localhost/test"},
			wantErr: "--users",
		},
		{
			name:    "poems must be >= 0",
			args:    []string{"--users", "5", "--poems", "-1", "--db", "postgres://localhost/test"},
			wantErr: "--poems",
		},
		{
			name:    "password min length",
			args:    []string{"--users", "5", "--poems", "10", "--password", "short", "--db", "postgres://localhost/test"},
			wantErr: "--password",
		},
		{
			name:    "missing database url",
			args:    []string{"--users", "5", "--poems", "10"},
			wantErr: "database URL",
		},
		{
			name:    "invalid anchor timestamp",
			args:    []string{"--users", "5", "--poems", "10", "--anchor", "not-a-timestamp", "--db", "postgres://localhost/test"},
			wantErr: "--anchor",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tc.env[k] }
			var buf bytes.Buffer
			logger := platform.NewLogger(&buf)
			err := run(context.Background(), tc.args, getenv, logger)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestDeterministicDatasetGenerationAndAuthPassword(t *testing.T) {
	t.Parallel()

	anchor := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cfg := seedConfig{
		Users:    25,
		Poems:    100,
		Seed:     42,
		Anchor:   anchor,
		Password: defaultPassword,
	}

	dsA, err := generateDataset(cfg)
	if err != nil {
		t.Fatalf("generateDataset A: %v", err)
	}
	dsB, err := generateDataset(cfg)
	if err != nil {
		t.Fatalf("generateDataset B: %v", err)
	}

	if len(dsA.Users) != 25 || len(dsA.Poems) != 100 {
		t.Fatalf("unexpected counts: users=%d poems=%d", len(dsA.Users), len(dsA.Poems))
	}

	// Verify deterministic Argon2id hash works with auth.VerifyPassword.
	ok, err := auth.VerifyPassword(defaultPassword, dsA.Users[0].PasswordHash)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(defaultPassword) = (%v, %v), want (true, nil)", ok, err)
	}
	badOK, err := auth.VerifyPassword("WrongPass123!", dsA.Users[0].PasswordHash)
	if err != nil || badOK {
		t.Fatalf("VerifyPassword(wrong) = (%v, %v), want (false, nil)", badOK, err)
	}

	// Verify UUIDv7 structure, corpus constraints, and determinism.
	langCounts := make(map[string]int)
	for i := range dsA.Users {
		uA, uB := dsA.Users[i], dsB.Users[i]
		if uA.ID != uB.ID || uA.PasswordHash != uB.PasswordHash || uA.DisplayName != uB.DisplayName {
			t.Fatalf("non-deterministic user at index %d", i)
		}
		if uA.ID.Version() != 7 || uA.ID.Variant() != uuid.RFC4122 {
			t.Fatalf("user %d ID %s is not RFC4122 UUIDv7", i, uA.ID)
		}
		langCounts[uA.PrimaryLanguage]++
	}
	for _, lang := range supportedLanguages {
		if langCounts[lang] != 5 {
			t.Fatalf("user primary language %s count = %d, want 5", lang, langCounts[lang])
		}
	}

	if len(dsA.Hashtags) < 180 {
		t.Fatalf("expected ~200 hashtags, got %d", len(dsA.Hashtags))
	}
	for i, h := range dsA.Hashtags {
		nRunes := utf8.RuneCountInString(h.NormalizedTag)
		dRunes := utf8.RuneCountInString(h.DisplayTag)
		if nRunes < 1 || nRunes > 30 || dRunes < 1 || dRunes > 30 {
			t.Fatalf("hashtag %d rune length out of bounds: norm=%d disp=%d", i, nRunes, dRunes)
		}
	}

	for i := range dsA.Poems {
		pA, pB := dsA.Poems[i], dsB.Poems[i]
		if pA.ID != pB.ID || pA.SearchText != pB.SearchText || !bytes.Equal(pA.ProsodyResult, pB.ProsodyResult) {
			t.Fatalf("non-deterministic poem at index %d", i)
		}
		if pA.ID.Version() != 7 || pA.ID.Variant() != uuid.RFC4122 {
			t.Fatalf("poem %d ID %s is not RFC4122 UUIDv7", i, pA.ID)
		}
		tLen := utf8.RuneCountInString(pA.Title)
		cLen := utf8.RuneCountInString(pA.Content)
		if tLen < 1 || tLen > 120 || cLen < 10 || cLen > 15000 {
			t.Fatalf("poem %d length out of bounds: title=%d content=%d", i, tLen, cLen)
		}
		if !json.Valid(pA.ProsodyResult) || pA.SearchText == "" {
			t.Fatalf("poem %d missing valid prosody or search_text", i)
		}
	}
}

func startSeedPostgres(t *testing.T) (context.Context, string, *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_seed_test"),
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

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err := platform.NewDBPool(ctx, connStr)
	if err != nil {
		t.Fatalf("new db pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return ctx, connStr, pool
}

type dbSnapshot struct {
	UserIDs     []uuid.UUID
	HashtagIDs  []uuid.UUID
	PoemRows    []poemSnapshot
	CommentIDs  []uuid.UUID
	TableCounts map[string]int64
}

type poemSnapshot struct {
	ID            uuid.UUID
	SearchText    string
	ProsodyResult string
}

func captureSnapshot(ctx context.Context, t *testing.T, pool *pgxpool.Pool) dbSnapshot {
	t.Helper()
	snap := dbSnapshot{
		TableCounts: make(map[string]int64),
	}

	tables := []string{"users", "hashtags", "poems", "poem_hashtags", "blocks", "follows", "poem_likes", "reposts", "comments", "languages"}
	for _, tbl := range tables {
		var cnt int64
		if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+tbl).Scan(&cnt); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		snap.TableCounts[tbl] = cnt
	}

	uRows, err := pool.Query(ctx, `SELECT id FROM users ORDER BY username ASC`)
	if err != nil {
		t.Fatalf("query users: %v", err)
	}
	defer uRows.Close()
	for uRows.Next() {
		var id uuid.UUID
		if err := uRows.Scan(&id); err != nil {
			t.Fatalf("scan user id: %v", err)
		}
		snap.UserIDs = append(snap.UserIDs, id)
	}

	hRows, err := pool.Query(ctx, `SELECT id FROM hashtags ORDER BY normalized_tag ASC`)
	if err != nil {
		t.Fatalf("query hashtags: %v", err)
	}
	defer hRows.Close()
	for hRows.Next() {
		var id uuid.UUID
		if err := hRows.Scan(&id); err != nil {
			t.Fatalf("scan hashtag id: %v", err)
		}
		snap.HashtagIDs = append(snap.HashtagIDs, id)
	}

	pRows, err := pool.Query(ctx, `SELECT id, search_text, prosody_result::text FROM poems ORDER BY id ASC`)
	if err != nil {
		t.Fatalf("query poems: %v", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var row poemSnapshot
		if err := pRows.Scan(&row.ID, &row.SearchText, &row.ProsodyResult); err != nil {
			t.Fatalf("scan poem row: %v", err)
		}
		snap.PoemRows = append(snap.PoemRows, row)
	}

	cRows, err := pool.Query(ctx, `SELECT id FROM comments ORDER BY id ASC`)
	if err != nil {
		t.Fatalf("query comments: %v", err)
	}
	defer cRows.Close()
	for cRows.Next() {
		var id uuid.UUID
		if err := cRows.Scan(&id); err != nil {
			t.Fatalf("scan comment id: %v", err)
		}
		snap.CommentIDs = append(snap.CommentIDs, id)
	}

	return snap
}

func TestSeedDeterminismAndQueryability(t *testing.T) {
	ctx, connStr, pool := startSeedPostgres(t)
	anchorStr := "2026-06-01T12:00:00Z"
	anchorTime, _ := time.Parse(time.RFC3339, anchorStr)

	var logBuf bytes.Buffer
	logger := platform.NewLogger(&logBuf)

	devEnv := func(k string) string {
		if k == "DATABASE_URL" {
			return connStr
		}
		return "development"
	}

	baseArgs := []string{"--users", "25", "--poems", "100", "--seed", "42", "--anchor", anchorStr}

	// 1. Initial seed run succeeds and emits structured JSON slog summary.
	if err := run(ctx, baseArgs, devEnv, logger); err != nil {
		t.Fatalf("initial seed run failed: %v", err)
	}
	var logPayload map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logBuf.Bytes()), &logPayload); err != nil {
		t.Fatalf("expected JSON slog summary, got %q: %v", logBuf.String(), err)
	}
	if logPayload["msg"] != "synthetic seed completed" {
		t.Fatalf("unexpected log msg: %v", logPayload["msg"])
	}

	snap1 := captureSnapshot(ctx, t, pool)
	if snap1.TableCounts["users"] != 25 || snap1.TableCounts["poems"] != 100 || snap1.TableCounts["languages"] != 5 {
		t.Fatalf("unexpected initial counts: %+v", snap1.TableCounts)
	}

	// 2. Non-empty DB refusal without --reset.
	if err := run(ctx, baseArgs, devEnv, logger); err == nil || !strings.Contains(err.Error(), "--reset") {
		t.Fatalf("expected non-empty DB error mentioning --reset, got %v", err)
	}

	// 3. APP_ENV=production refusal even with --reset against live DB.
	prodEnv := func(k string) string {
		switch k {
		case "APP_ENV":
			return "production"
		case "DATABASE_URL":
			return connStr
		default:
			return ""
		}
	}
	if err := run(ctx, append(baseArgs, "--reset"), prodEnv, logger); err == nil || !strings.Contains(err.Error(), "APP_ENV=production") {
		t.Fatalf("expected production refusal, got %v", err)
	}

	// 4. Second run with --reset produces bit-for-bit identical rows and IDs.
	resetArgs := append(append([]string{}, baseArgs...), "--reset")
	if err := run(ctx, resetArgs, devEnv, logger); err != nil {
		t.Fatalf("reset seed run failed: %v", err)
	}
	snap2 := captureSnapshot(ctx, t, pool)

	for tbl, c1 := range snap1.TableCounts {
		if snap2.TableCounts[tbl] != c1 {
			t.Fatalf("table %s count mismatch across reset runs: %d vs %d", tbl, c1, snap2.TableCounts[tbl])
		}
	}
	if len(snap1.UserIDs) != len(snap2.UserIDs) {
		t.Fatalf("user ID slice length mismatch")
	}
	for i := range snap1.UserIDs {
		if snap1.UserIDs[i] != snap2.UserIDs[i] {
			t.Fatalf("user ID mismatch at %d: %s vs %s", i, snap1.UserIDs[i], snap2.UserIDs[i])
		}
	}
	for i := range snap1.HashtagIDs {
		if snap1.HashtagIDs[i] != snap2.HashtagIDs[i] {
			t.Fatalf("hashtag ID mismatch at %d", i)
		}
	}
	for i := range snap1.PoemRows {
		if snap1.PoemRows[i] != snap2.PoemRows[i] {
			t.Fatalf("poem snapshot mismatch at %d", i)
		}
	}
	for i := range snap1.CommentIDs {
		if snap1.CommentIDs[i] != snap2.CommentIDs[i] {
			t.Fatalf("comment ID mismatch at %d", i)
		}
	}

	// 5. Verify password hash stored in Postgres passes auth.VerifyPassword.
	var storedHash string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE username = 'seed_user_00001'`).Scan(&storedHash); err != nil {
		t.Fatalf("query stored password hash: %v", err)
	}
	if ok, err := auth.VerifyPassword(defaultPassword, storedHash); err != nil || !ok {
		t.Fatalf("VerifyPassword on DB user = (%v, %v), want (true, nil)", ok, err)
	}

	// 6. SQL reconciliation of all 7 denormalized counters and graph/block invariants.
	reconcileQueries := []struct {
		name  string
		query string
	}{
		{
			name: "users.poems_count",
			query: `SELECT COUNT(*) FROM users u
				WHERE u.poems_count <> (
					SELECT COUNT(*) FROM poems p
					WHERE p.author_id = u.id AND p.status = 'published' AND p.is_hidden = FALSE
				)`,
		},
		{
			name: "users.followers_count",
			query: `SELECT COUNT(*) FROM users u
				WHERE u.followers_count <> (SELECT COUNT(*) FROM follows f WHERE f.following_id = u.id)`,
		},
		{
			name: "users.following_count",
			query: `SELECT COUNT(*) FROM users u
				WHERE u.following_count <> (SELECT COUNT(*) FROM follows f WHERE f.follower_id = u.id)`,
		},
		{
			name: "poems.likes_count",
			query: `SELECT COUNT(*) FROM poems p
				WHERE p.likes_count <> (SELECT COUNT(*) FROM poem_likes l WHERE l.poem_id = p.id)`,
		},
		{
			name: "poems.comments_count",
			query: `SELECT COUNT(*) FROM poems p
				WHERE p.comments_count <> (SELECT COUNT(*) FROM comments c WHERE c.poem_id = p.id)`,
		},
		{
			name: "poems.reposts_count",
			query: `SELECT COUNT(*) FROM poems p
				WHERE p.reposts_count <> (SELECT COUNT(*) FROM reposts r WHERE r.poem_id = p.id)`,
		},
		{
			name: "comments.replies_count",
			query: `SELECT COUNT(*) FROM comments c
				WHERE c.replies_count <> (SELECT COUNT(*) FROM comments r WHERE r.parent_id = c.id)`,
		},
		{
			name: "follows disjoint from bidirectional blocks",
			query: `SELECT COUNT(*) FROM follows f
				JOIN blocks b ON (b.blocker_id = f.follower_id AND b.blocked_id = f.following_id)
				              OR (b.blocker_id = f.following_id AND b.blocked_id = f.follower_id)`,
		},
		{
			name: "poem_likes exclude hidden/unpublished and blocked pairs",
			query: `SELECT COUNT(*) FROM poem_likes l
				JOIN poems p ON p.id = l.poem_id
				LEFT JOIN blocks b ON (b.blocker_id = l.user_id AND b.blocked_id = p.author_id)
				                   OR (b.blocker_id = p.author_id AND b.blocked_id = l.user_id)
				WHERE p.status <> 'published' OR p.is_hidden = TRUE OR b.blocker_id IS NOT NULL`,
		},
		{
			name: "reposts exclude hidden/unpublished and blocked pairs",
			query: `SELECT COUNT(*) FROM reposts r
				JOIN poems p ON p.id = r.poem_id
				LEFT JOIN blocks b ON (b.blocker_id = r.user_id AND b.blocked_id = p.author_id)
				                   OR (b.blocker_id = p.author_id AND b.blocked_id = r.user_id)
				WHERE p.status <> 'published' OR p.is_hidden = TRUE OR b.blocker_id IS NOT NULL`,
		},
		{
			name: "comments exclude hidden/unpublished, blocked pairs, and invalid depth-2 parents",
			query: `SELECT COUNT(*) FROM comments c
				JOIN poems p ON p.id = c.poem_id
				LEFT JOIN comments parent ON parent.id = c.parent_id
				LEFT JOIN blocks bp ON (bp.blocker_id = c.author_id AND bp.blocked_id = p.author_id)
				                    OR (bp.blocker_id = p.author_id AND bp.blocked_id = c.author_id)
				LEFT JOIN blocks bpar ON parent.id IS NOT NULL AND (
					(bpar.blocker_id = c.author_id AND bpar.blocked_id = parent.author_id)
					OR (bpar.blocker_id = parent.author_id AND bpar.blocked_id = c.author_id)
				)
				WHERE p.status <> 'published'
				   OR p.is_hidden = TRUE
				   OR bp.blocker_id IS NOT NULL
				   OR bpar.blocker_id IS NOT NULL
				   OR (c.parent_id IS NOT NULL AND (parent.parent_id IS NOT NULL OR parent.poem_id <> c.poem_id))`,
		},
	}

	for _, check := range reconcileQueries {
		var drift int64
		if err := pool.QueryRow(ctx, check.query).Scan(&drift); err != nil {
			t.Fatalf("reconcile query %s failed: %v", check.name, err)
		}
		if drift != 0 {
			t.Fatalf("reconcile check %q found %d violations", check.name, drift)
		}
	}

	// 7. Verify For You feed and 5-language normalized Search queries return non-empty results.
	queries := db.New(pool)
	discSvc := discovery.NewService(queries, nil, "http://localhost:9000/qafia-media", slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
	discSvc.WithClock(func() time.Time { return anchorTime })

	viewer := &auth.Principal{
		UserID:            snap2.UserIDs[0],
		Role:              "user",
		EmailVerified:     true,
		TokenVersion:      1,
		PrimaryLanguage:   textnorm.LangEN,
		SelectedLanguages: []string{textnorm.LangEN, textnorm.LangAR},
	}

	forYou, errResp := discSvc.GetForYouFeed(ctx, viewer, discovery.ForYouInput{Limit: 20})
	if errResp != nil {
		t.Fatalf("GetForYouFeed failed: %+v", errResp)
	}
	if len(forYou.Items) == 0 {
		t.Fatalf("expected non-empty For You feed results")
	}

	searchCases := []struct {
		lang  string
		query string
	}{
		{lang: textnorm.LangEN, query: "lantern"},
		{lang: textnorm.LangUR, query: "شام"},
		{lang: textnorm.LangTR, query: "istanbul"},
		{lang: textnorm.LangBN, query: "নদী"},
		{lang: textnorm.LangAR, query: "المدينة"},
	}

	for _, sc := range searchCases {
		res, errResp := discSvc.Search(ctx, viewer, discovery.SearchInput{
			Q:        sc.query,
			Type:     "poems",
			Language: sc.lang,
			Limit:    10,
		})
		if errResp != nil {
			t.Fatalf("Search(%s, %q) failed: %+v", sc.lang, sc.query, errResp)
		}
		if len(res.Data.Poems) == 0 {
			t.Fatalf("Search(%s, %q) returned 0 poems, want >= 1", sc.lang, sc.query)
		}
	}
}
