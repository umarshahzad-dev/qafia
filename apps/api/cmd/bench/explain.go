package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	defaultMinPoems      = 100000
	defaultExplainWait   = 2 * time.Minute
	defaultPageLimit     = int32(20)
	explainAnalyzePrefix = "EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT)\n"
)

var (
	errExplained = errors.New("query explained")

	planningTimeRe = regexp.MustCompile(`Planning Time:\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)
	execTimeRe     = regexp.MustCompile(`Execution Time:\s*([0-9]+(?:\.[0-9]+)?)\s*ms`)
	buffersRe      = regexp.MustCompile(`Buffers:\s*shared(?:\s+hit=(\d+))?(?:\s+read=(\d+))?`)
	seqScanRe      = regexp.MustCompile(`(?:Parallel\s+)?Seq Scan on\s+([a-zA-Z0-9_."]+)`)

	disallowedSeqScanTables = map[string]struct{}{
		"poems":   {},
		"follows": {},
		"blocks":  {},
	}
)

type explainConfig struct {
	DBURL        string
	MinPoems     int
	EnforcePlans bool
	Verbose      bool
	Timeout      time.Duration
}

type explainStats struct {
	PlanningTimeMs  float64
	ExecutionTimeMs float64
	SharedHit       int64
	SharedRead      int64
	ScanSummary     string
	SeqScanTables   []string
}

type explainQueryResult struct {
	Name       string
	Gated      bool
	Stats      explainStats
	Disallowed []string
	PlanLines  []string
}

type explainDBTX struct {
	pool      *pgxpool.Pool
	lastLines []string
}

func (e *explainDBTX) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("exec not supported in explainDBTX")
}

func (e *explainDBTX) QueryRow(context.Context, string, ...interface{}) pgx.Row {
	return nil
}

func (e *explainDBTX) Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error) {
	rows, err := e.pool.Query(ctx, explainAnalyzePrefix+sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	lines := make([]string, 0, 32)
	for rows.Next() {
		var line string
		if scanErr := rows.Scan(&line); scanErr != nil {
			return nil, fmt.Errorf("scan explain line: %w", scanErr)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate explain lines: %w", err)
	}
	e.lastLines = lines
	return nil, errExplained
}

func runExplain(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	dbFlag := fs.String("db", "", "PostgreSQL connection string (defaults to DATABASE_URL)")
	minPoemsFlag := fs.Int("min-poems", defaultMinPoems, "Minimum poems row count required")
	enforcePlansFlag := fs.Bool("enforce-plans", true, "Fail if any gated query performs a Seq Scan on poems, follows, or blocks")
	verboseFlag := fs.Bool("verbose", false, "Print full EXPLAIN (ANALYZE, BUFFERS) plans")
	timeoutFlag := fs.Duration("timeout", defaultExplainWait, "Total timeout for explain suite")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse explain flags: %w", err)
	}

	cfg := explainConfig{
		DBURL:        resolveDBURL(*dbFlag, getenv),
		MinPoems:     *minPoemsFlag,
		EnforcePlans: *enforcePlansFlag,
		Verbose:      *verboseFlag,
		Timeout:      *timeoutFlag,
	}
	return executeExplainSuite(ctx, cfg, stdout, logger)
}

func executeExplainSuite(ctx context.Context, cfg explainConfig, stdout io.Writer, logger *slog.Logger) error {
	if cfg.DBURL == "" {
		return errors.New("database URL is required via --db or DATABASE_URL")
	}
	if cfg.MinPoems < 0 {
		return errors.New("--min-poems must be >= 0")
	}
	if cfg.Timeout <= 0 {
		return errors.New("--timeout must be > 0")
	}

	runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	pool, err := platform.NewDBPool(runCtx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	var poemsCount, usersCount int64
	if err := pool.QueryRow(runCtx, `SELECT (SELECT COUNT(*) FROM poems), (SELECT COUNT(*) FROM users)`).Scan(&poemsCount, &usersCount); err != nil {
		return fmt.Errorf("count database rows: %w", err)
	}
	if poemsCount < int64(cfg.MinPoems) {
		return fmt.Errorf("poems row count %d is below --min-poems %d", poemsCount, cfg.MinPoems)
	}

	if _, err := pool.Exec(runCtx, "VACUUM (ANALYZE) users, hashtags, poems, poem_hashtags, blocks, follows, poem_likes, reposts, comments"); err != nil {
		return fmt.Errorf("vacuum analyze tables: %w", err)
	}

	viewerID, anchorTS, err := loadExplainContext(runCtx, pool)
	if err != nil {
		return err
	}

	realQ := db.New(pool)
	hotPage1, err := realQ.ListForYouHotPoemsFast(runCtx, db.ListForYouHotPoemsFastParams{
		PrimaryLang:   textnorm.LangEN,
		SelectedLangs: []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangAR},
		ViewerID:      viewerID,
		AnchorTs:      anchorTS,
		PageLimit:     defaultPageLimit,
	})
	if err != nil {
		return fmt.Errorf("fetch page 1 cursor baseline: %w", err)
	}

	var cursorScore pgtype.Float8
	var cursorID uuid.NullUUID
	if len(hotPage1) > 0 {
		last := hotPage1[len(hotPage1)-1]
		cursorScore = pgtype.Float8{Float64: last.RankScore, Valid: true}
		cursorID = uuid.NullUUID{UUID: last.ID, Valid: true}
	}

	explainer := &explainDBTX{pool: pool}
	explainQ := db.New(explainer)

	type queryCase struct {
		name  string
		gated bool
		run   func() error
	}

	cases := []queryCase{
		{
			name:  "For You (hot page 1)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.ListForYouHotPoemsFast(runCtx, db.ListForYouHotPoemsFastParams{
					PrimaryLang:   textnorm.LangEN,
					SelectedLangs: []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangAR},
					ViewerID:      viewerID,
					AnchorTs:      anchorTS,
					PageLimit:     defaultPageLimit + 1,
				})
				return qErr
			},
		},
		{
			name:  "For You (hot page 2 cursor)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.ListForYouHotPoemsFast(runCtx, db.ListForYouHotPoemsFastParams{
					PrimaryLang:   textnorm.LangEN,
					SelectedLangs: []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangAR},
					ViewerID:      viewerID,
					AnchorTs:      anchorTS,
					CursorScore:   cursorScore,
					CursorID:      cursorID,
					PageLimit:     defaultPageLimit + 1,
				})
				return qErr
			},
		},
		{
			name:  "For You (lang=ur)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.ListForYouHotPoemsFast(runCtx, db.ListForYouHotPoemsFastParams{
					PrimaryLang:   textnorm.LangUR,
					SelectedLangs: []string{textnorm.LangUR},
					ViewerID:      viewerID,
					LangFilter:    pgtype.Text{String: textnorm.LangUR, Valid: true},
					AnchorTs:      anchorTS,
					PageLimit:     defaultPageLimit + 1,
				})
				return qErr
			},
		},
		{
			name:  "SearchPoems (en)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchPoems(runCtx, db.SearchPoemsParams{
					PageLimit:  defaultPageLimit + 1,
					LangFilter: pgtype.Text{String: textnorm.LangEN, Valid: true},
					NormQuery:  textnorm.NormalizeQuery(textnorm.LangEN, "lantern harbor"),
					ViewerID:   viewerID,
				})
				return qErr
			},
		},
		{
			name:  "SearchPoems (ur)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchPoems(runCtx, db.SearchPoemsParams{
					PageLimit:  defaultPageLimit + 1,
					LangFilter: pgtype.Text{String: textnorm.LangUR, Valid: true},
					NormQuery:  textnorm.NormalizeQuery(textnorm.LangUR, "چراغ شام"),
					ViewerID:   viewerID,
				})
				return qErr
			},
		},
		{
			name:  "SearchPoems (tr İ/ı)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchPoems(runCtx, db.SearchPoemsParams{
					PageLimit:  defaultPageLimit + 1,
					LangFilter: pgtype.Text{String: textnorm.LangTR, Valid: true},
					NormQuery:  textnorm.NormalizeQuery(textnorm.LangTR, "İstanbul Işık"),
					ViewerID:   viewerID,
				})
				return qErr
			},
		},
		{
			name:  "SearchPoems (bn)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchPoems(runCtx, db.SearchPoemsParams{
					PageLimit:  defaultPageLimit + 1,
					LangFilter: pgtype.Text{String: textnorm.LangBN, Valid: true},
					NormQuery:  textnorm.NormalizeQuery(textnorm.LangBN, "বর্ষা নদী"),
					ViewerID:   viewerID,
				})
				return qErr
			},
		},
		{
			name:  "SearchPoems (ar diacritics)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchPoems(runCtx, db.SearchPoemsParams{
					PageLimit:  defaultPageLimit + 1,
					LangFilter: pgtype.Text{String: textnorm.LangAR, Valid: true},
					NormQuery:  textnorm.NormalizeQuery(textnorm.LangAR, "القَصِيدَة المَطَرُ"),
					ViewerID:   viewerID,
				})
				return qErr
			},
		},
		{
			name:  "SearchUsers (prefix/trgm)",
			gated: true,
			run: func() error {
				_, qErr := explainQ.SearchUsers(runCtx, db.SearchUsersParams{
					PageLimit:   defaultPageLimit + 1,
					QueryNorm:   "clara",
					QueryPrefix: "clara",
					ViewerID:    viewerID,
				})
				return qErr
			},
		},
		{
			name:  "FollowingFeed (info)",
			gated: false,
			run: func() error {
				_, qErr := explainQ.ListFollowingFeedItems(runCtx, db.ListFollowingFeedItemsParams{
					ViewerID:  viewerID.UUID,
					PageLimit: defaultPageLimit + 1,
				})
				return qErr
			},
		},
		{
			name:  "ExplorePopular (info)",
			gated: false,
			run: func() error {
				_, qErr := explainQ.ListExplorePopularPoems(runCtx, db.ListExplorePopularPoemsParams{
					PageLimit: defaultPageLimit + 1,
					AnchorTs:  anchorTS,
					ViewerID:  viewerID,
				})
				return qErr
			},
		},
		{
			name:  "ExploreRecent (info)",
			gated: false,
			run: func() error {
				_, qErr := explainQ.ListExploreRecentPoems(runCtx, db.ListExploreRecentPoemsParams{
					PageLimit: defaultPageLimit + 1,
					ViewerID:  viewerID,
				})
				return qErr
			},
		},
	}

	results := make([]explainQueryResult, 0, len(cases))
	var failures []string

	for _, tc := range cases {
		explainer.lastLines = nil
		qErr := tc.run()
		if !errors.Is(qErr, errExplained) {
			return fmt.Errorf("explain %s: %w", tc.name, qErr)
		}
		stats, parseErr := parseExplainPlan(explainer.lastLines)
		if parseErr != nil {
			return fmt.Errorf("parse explain plan %s: %w", tc.name, parseErr)
		}
		disallowed := findDisallowedSeqScans(stats.SeqScanTables)
		if tc.gated && cfg.EnforcePlans && len(disallowed) > 0 {
			failures = append(failures, fmt.Sprintf("%s performed Seq Scan on %s", tc.name, strings.Join(disallowed, ", ")))
		}
		results = append(results, explainQueryResult{
			Name:       tc.name,
			Gated:      tc.gated,
			Stats:      stats,
			Disallowed: disallowed,
			PlanLines:  append([]string(nil), explainer.lastLines...),
		})
	}

	writeExplainReport(stdout, usersCount, poemsCount, results, cfg.Verbose)
	logger.Info("explain suite completed", "users", usersCount, "poems", poemsCount, "queries", len(results), "planFailures", len(failures))

	if len(failures) > 0 {
		return fmt.Errorf("gated EXPLAIN plan check failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func loadExplainContext(ctx context.Context, pool *pgxpool.Pool) (uuid.NullUUID, time.Time, error) {
	var viewer uuid.UUID
	err := pool.QueryRow(ctx, `
SELECT u.id
FROM users u
WHERE u.status = 'active'
  AND u.email_verified = TRUE
ORDER BY u.following_count DESC, u.id ASC
LIMIT 1
`).Scan(&viewer)
	if err != nil {
		return uuid.NullUUID{}, time.Time{}, fmt.Errorf("select active viewer for explain: %w", err)
	}

	var maxPub *time.Time
	if err := pool.QueryRow(ctx, `SELECT MAX(published_at) FROM poems WHERE status = 'published' AND is_hidden = FALSE`).Scan(&maxPub); err != nil {
		return uuid.NullUUID{}, time.Time{}, fmt.Errorf("select max published_at: %w", err)
	}
	anchor := time.Now().UTC()
	if maxPub != nil {
		anchor = maxPub.UTC()
	}
	return uuid.NullUUID{UUID: viewer, Valid: true}, anchor, nil
}

func parseExplainPlan(lines []string) (explainStats, error) {
	if len(lines) == 0 {
		return explainStats{}, errors.New("empty explain plan output")
	}

	var stats explainStats
	seqSeen := make(map[string]struct{})
	scanKinds := make([]string, 0, 4)
	scanKindSeen := make(map[string]struct{})
	capturedRootBuffers := false

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if m := planningTimeRe.FindStringSubmatch(line); len(m) == 2 {
			val, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				return explainStats{}, fmt.Errorf("parse planning time %q: %w", m[1], err)
			}
			stats.PlanningTimeMs = val
			continue
		}
		if m := execTimeRe.FindStringSubmatch(line); len(m) == 2 {
			val, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				return explainStats{}, fmt.Errorf("parse execution time %q: %w", m[1], err)
			}
			stats.ExecutionTimeMs = val
			continue
		}
		if !capturedRootBuffers && strings.HasPrefix(line, "Buffers:") {
			if m := buffersRe.FindStringSubmatch(line); len(m) == 3 {
				if m[1] != "" {
					v, _ := strconv.ParseInt(m[1], 10, 64)
					stats.SharedHit = v
				}
				if m[2] != "" {
					v, _ := strconv.ParseInt(m[2], 10, 64)
					stats.SharedRead = v
				}
				capturedRootBuffers = true
			}
			continue
		}
		if m := seqScanRe.FindStringSubmatch(line); len(m) == 2 {
			tbl := normalizeRelationName(m[1])
			if _, ok := seqSeen[tbl]; !ok {
				seqSeen[tbl] = struct{}{}
				stats.SeqScanTables = append(stats.SeqScanTables, tbl)
			}
		}
		for _, kind := range []string{"Index Only Scan", "Index Scan", "Bitmap Index Scan", "Bitmap Heap Scan", "Seq Scan"} {
			if strings.Contains(line, kind) {
				if _, ok := scanKindSeen[kind]; !ok {
					scanKindSeen[kind] = struct{}{}
					scanKinds = append(scanKinds, kind)
				}
			}
		}
	}

	if len(scanKinds) == 0 {
		stats.ScanSummary = "Other"
	} else {
		stats.ScanSummary = strings.Join(scanKinds, ", ")
	}
	return stats, nil
}

func normalizeRelationName(raw string) string {
	cleaned := strings.Trim(strings.TrimSpace(raw), `"`)
	if dot := strings.LastIndex(cleaned, "."); dot >= 0 {
		cleaned = cleaned[dot+1:]
	}
	return strings.ToLower(strings.Trim(cleaned, `"`))
}

func findDisallowedSeqScans(tables []string) []string {
	var bad []string
	for _, t := range tables {
		if _, disallowed := disallowedSeqScanTables[t]; disallowed {
			bad = append(bad, t)
		}
	}
	return bad
}

func writeExplainReport(w io.Writer, usersCount, poemsCount int64, results []explainQueryResult, verbose bool) {
	_, _ = fmt.Fprintf(w, "Database rows: users=%d poems=%d\n\n", usersCount, poemsCount)
	_, _ = fmt.Fprintln(w, "| Query | Tier | Plan (ms) | Exec (ms) | Shared Hit | Shared Read | Scans | Seq Scan Tables |")
	_, _ = fmt.Fprintln(w, "| --- | --- | ---: | ---: | ---: | ---: | --- | --- |")
	for _, r := range results {
		tier := "info"
		if r.Gated {
			tier = "gated"
		}
		seqCol := "none"
		if len(r.Stats.SeqScanTables) > 0 {
			seqCol = strings.Join(r.Stats.SeqScanTables, ", ")
		}
		_, _ = fmt.Fprintf(
			w,
			"| %s | %s | %.2f | %.2f | %d | %d | %s | %s |\n",
			r.Name,
			tier,
			r.Stats.PlanningTimeMs,
			r.Stats.ExecutionTimeMs,
			r.Stats.SharedHit,
			r.Stats.SharedRead,
			r.Stats.ScanSummary,
			seqCol,
		)
	}
	if verbose {
		for _, r := range results {
			_, _ = fmt.Fprintf(w, "\n### %s\n```text\n%s\n```\n", r.Name, strings.Join(r.PlanLines, "\n"))
		}
	}
}
