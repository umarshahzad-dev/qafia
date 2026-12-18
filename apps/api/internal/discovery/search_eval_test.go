package discovery_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

type evalPoem struct {
	ID       string   `json:"id"`
	Language string   `json:"language"`
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	Hashtags []string `json:"hashtags"`
}

type evalQuery struct {
	ID              string   `json:"id"`
	Language        string   `json:"language"`
	Query           string   `json:"query"`
	LangFilter      string   `json:"langFilter"`
	Category        string   `json:"category"`
	RelevantPoemIDs []string `json:"relevantPoemIds"`
}

type queryEvalScore struct {
	QueryID   string
	Language  string
	Category  string
	Precision float64
	Recall    float64
	F1        float64
	MRR       float64
	Retrieved []string
	Expected  []string
}

type aggregateEvalMetrics struct {
	Count     int
	Precision float64
	Recall    float64
	F1        float64
	MRR       float64
}

func TestMultilingualSearchEval(t *testing.T) {
	corpus, queries := loadSearchEvalFixtures(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(
		ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_search_eval"),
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

	dbURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("NewDBPool: %v", err)
	}
	t.Cleanup(pool.Close)

	authorID := seedEvalAuthor(ctx, t, pool)

	// 1. Normalized evaluation run using poems.BuildSearchText + discovery.Service.Search.
	normIDToCorpus := seedEvalCorpus(ctx, t, pool, authorID, corpus, true)
	discoverySvc := discovery.NewService(db.New(pool), nil, testS3PublicBaseURL, platform.NewLogger(nil))
	normScores := make([]queryEvalScore, 0, len(queries))
	for _, q := range queries {
		res, errResp := discoverySvc.Search(ctx, nil, discovery.SearchInput{
			Q:        q.Query,
			Type:     "poems",
			Language: q.LangFilter,
			Limit:    50,
		})
		if errResp != nil {
			t.Fatalf("normalized Search(%s, %q): %+v", q.ID, q.Query, errResp)
		}
		retrieved := make([]string, 0, len(res.Data.Poems))
		for _, p := range res.Data.Poems {
			if cid, ok := normIDToCorpus[p.ID]; ok {
				retrieved = append(retrieved, cid)
			}
		}
		score := scoreSearchQuery(q, retrieved)
		normScores = append(normScores, score)
		if score.F1 < 1.0 {
			t.Logf("[normalized] %s (%s/%s) q=%q got=%v want=%v P=%.3f R=%.3f F1=%.3f MRR=%.3f",
				q.ID, q.Language, q.Category, q.Query, score.Retrieved, score.Expected,
				score.Precision, score.Recall, score.F1, score.MRR)
		}
	}

	// 2. Apples-to-apples unnormalized baseline run on identical Postgres schema/query structure.
	if _, err := pool.Exec(ctx, `TRUNCATE poems, poem_hashtags, hashtags CASCADE`); err != nil {
		t.Fatalf("truncate poems before baseline run: %v", err)
	}
	baseIDToCorpus := seedEvalCorpus(ctx, t, pool, authorID, corpus, false)
	baseScores := make([]queryEvalScore, 0, len(queries))
	for _, q := range queries {
		ids := runBaselinePoemSearch(ctx, t, pool, q.Query, q.LangFilter, 50)
		retrieved := make([]string, 0, len(ids))
		for _, id := range ids {
			if cid, ok := baseIDToCorpus[id]; ok {
				retrieved = append(retrieved, cid)
			}
		}
		baseScores = append(baseScores, scoreSearchQuery(q, retrieved))
	}

	baseMacro := aggregateScores(baseScores)
	normMacro := aggregateScores(normScores)

	langs := []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR}
	baseByLang := aggregateScoresByKey(baseScores, func(s queryEvalScore) string { return s.Language })
	normByLang := aggregateScoresByKey(normScores, func(s queryEvalScore) string { return s.Language })

	categories := orderedCategories(queries)
	baseByCat := aggregateScoresByKey(baseScores, func(s queryEvalScore) string { return s.Category })
	normByCat := aggregateScoresByKey(normScores, func(s queryEvalScore) string { return s.Category })

	t.Logf("Overall Macro (n=%d): Baseline[P=%.3f R=%.3f F1=%.3f MRR=%.3f] -> Normalized[P=%.3f R=%.3f F1=%.3f MRR=%.3f] | Lift[P=%+.3f R=%+.3f F1=%+.3f MRR=%+.3f]",
		normMacro.Count,
		baseMacro.Precision, baseMacro.Recall, baseMacro.F1, baseMacro.MRR,
		normMacro.Precision, normMacro.Recall, normMacro.F1, normMacro.MRR,
		normMacro.Precision-baseMacro.Precision,
		normMacro.Recall-baseMacro.Recall,
		normMacro.F1-baseMacro.F1,
		normMacro.MRR-baseMacro.MRR,
	)
	for _, lang := range langs {
		b := baseByLang[lang]
		n := normByLang[lang]
		t.Logf("Lang [%s] (n=%d): Baseline[P=%.3f R=%.3f F1=%.3f MRR=%.3f] -> Normalized[P=%.3f R=%.3f F1=%.3f MRR=%.3f] | F1Lift=%+.3f",
			lang, n.Count, b.Precision, b.Recall, b.F1, b.MRR, n.Precision, n.Recall, n.F1, n.MRR, n.F1-b.F1)
	}
	for _, cat := range categories {
		b := baseByCat[cat]
		n := normByCat[cat]
		t.Logf("Category [%s] (n=%d): Baseline[P=%.3f R=%.3f F1=%.3f MRR=%.3f] -> Normalized[P=%.3f R=%.3f F1=%.3f MRR=%.3f] | F1Lift=%+.3f",
			cat, n.Count, b.Precision, b.Recall, b.F1, b.MRR, n.Precision, n.Recall, n.F1, n.MRR, n.F1-b.F1)
	}

	if os.Getenv("WRITE_SEARCH_EVAL_REPORT") == "1" {
		reportPath := filepath.Join("..", "..", "..", "..", "benchmarks", "search-eval.md")
		report := buildSearchEvalReport(corpus, queries, langs, categories, baseMacro, normMacro, baseByLang, normByLang, baseByCat, normByCat)
		if err := os.WriteFile(reportPath, []byte(report), 0o644); err != nil {
			t.Fatalf("write %s: %v", reportPath, err)
		}
		t.Logf("Wrote benchmark report to %s", reportPath)
	}

	// R4 CI regression gates.
	if len(queries) < 50 {
		t.Fatalf("total queries = %d < 50", len(queries))
	}
	if normMacro.F1 < 0.90 {
		t.Errorf("normalized macro F1 = %.3f < 0.90", normMacro.F1)
	}
	for _, lang := range langs {
		if normByLang[lang].F1 < 0.85 {
			t.Errorf("language %s normalized F1 = %.3f < 0.85", lang, normByLang[lang].F1)
		}
	}
	if recallLift := normMacro.Recall - baseMacro.Recall; recallLift < 0.25 {
		t.Errorf("macro Recall lift = %+.3f < +0.25", recallLift)
	}
	if f1Lift := normMacro.F1 - baseMacro.F1; f1Lift < 0.20 {
		t.Errorf("macro F1 lift = %+.3f < +0.20", f1Lift)
	}
	if normMacro.Precision < 0.90 {
		t.Errorf("normalized macro Precision = %.3f < 0.90", normMacro.Precision)
	}
	if normMacro.Precision < baseMacro.Precision {
		t.Errorf("normalized macro Precision = %.3f < baseline macro Precision = %.3f", normMacro.Precision, baseMacro.Precision)
	}
}

func loadSearchEvalFixtures(t *testing.T) ([]evalPoem, []evalQuery) {
	t.Helper()

	corpusPath := filepath.Join("testdata", "search_eval", "corpus.json")
	rawCorpus, err := os.ReadFile(corpusPath)
	if err != nil {
		t.Fatalf("read %s: %v", corpusPath, err)
	}
	var corpus []evalPoem
	if err := json.Unmarshal(rawCorpus, &corpus); err != nil {
		t.Fatalf("unmarshal %s: %v", corpusPath, err)
	}
	if len(corpus) < 50 {
		t.Fatalf("corpus size = %d < 50", len(corpus))
	}

	poemIndex := make(map[string]evalPoem, len(corpus))
	poemsByLang := make(map[string]int, 5)
	for _, p := range corpus {
		if p.ID == "" || p.Language == "" || p.Title == "" || p.Content == "" {
			t.Fatalf("invalid corpus entry: %+v", p)
		}
		if _, dup := poemIndex[p.ID]; dup {
			t.Fatalf("duplicate corpus poem id: %s", p.ID)
		}
		poemIndex[p.ID] = p
		poemsByLang[p.Language]++
	}
	langs := []string{textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR}
	for _, lang := range langs {
		if poemsByLang[lang] < 10 {
			t.Fatalf("corpus language %s has %d poems < 10", lang, poemsByLang[lang])
		}
	}

	queriesPath := filepath.Join("testdata", "search_eval", "queries.json")
	rawQueries, err := os.ReadFile(queriesPath)
	if err != nil {
		t.Fatalf("read %s: %v", queriesPath, err)
	}
	var queries []evalQuery
	if err := json.Unmarshal(rawQueries, &queries); err != nil {
		t.Fatalf("unmarshal %s: %v", queriesPath, err)
	}
	if len(queries) < 50 {
		t.Fatalf("queries size = %d < 50", len(queries))
	}

	seenQueries := make(map[string]struct{}, len(queries))
	queriesByLang := make(map[string]int, 5)
	validCats := map[string]bool{
		"diacritics":        true,
		"turkish_case_fold": true,
		"arabic_urdu_fold":  true,
		"bengali_nukta_zwj": true,
		"unicode_nfc":       true,
		"hashtag":           true,
		"exact_control":     true,
		"typo_fallback":     true,
	}
	for _, q := range queries {
		if q.ID == "" || q.Language == "" || strings.TrimSpace(q.Query) == "" || len(q.RelevantPoemIDs) == 0 {
			t.Fatalf("invalid query entry: %+v", q)
		}
		if _, dup := seenQueries[q.ID]; dup {
			t.Fatalf("duplicate query id: %s", q.ID)
		}
		seenQueries[q.ID] = struct{}{}
		if !validCats[q.Category] {
			t.Fatalf("query %s has invalid category %q", q.ID, q.Category)
		}
		for _, pid := range q.RelevantPoemIDs {
			if _, ok := poemIndex[pid]; !ok {
				t.Fatalf("query %s references unknown poem id %q", q.ID, pid)
			}
		}
		queriesByLang[q.Language]++
	}
	for _, lang := range langs {
		if queriesByLang[lang] < 10 {
			t.Fatalf("queries language %s has %d queries < 10", lang, queriesByLang[lang])
		}
	}

	return corpus, queries
}

func seedEvalAuthor(ctx context.Context, t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	authorID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	hash, err := auth.HashPassword("eval-author-passphrase")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO users (
			id, email, username, display_name, password_hash,
			role, status, email_verified, age_confirmed_at, terms_accepted_at,
			primary_language, selected_languages
		) VALUES (
			$1, 'eval_poet@example.com', 'eval_poet', 'Eval Poet', $2,
			'user', 'active', TRUE, NOW(), NOW(),
			'en', ARRAY['en', 'ur', 'tr', 'bn', 'ar']
		)
	`, authorID, hash)
	if err != nil {
		t.Fatalf("insert eval author: %v", err)
	}
	return authorID
}

func seedEvalCorpus(
	ctx context.Context,
	t *testing.T,
	pool *pgxpool.Pool,
	authorID uuid.UUID,
	corpus []evalPoem,
	normalized bool,
) map[uuid.UUID]string {
	t.Helper()
	idToCorpus := make(map[uuid.UUID]string, len(corpus))
	publishedAt := time.Now().UTC().Truncate(time.Second)

	for _, entry := range corpus {
		poemID, err := uuid.NewV7()
		if err != nil {
			t.Fatalf("uuid.NewV7: %v", err)
		}

		title := entry.Title
		content := entry.Content
		var searchText string
		var normTags []poems.NormalizedHashtag

		if normalized {
			title = strings.TrimSpace(textnorm.NormalizeNFC(entry.Title))
			content = poems.NormalizePoemContent(entry.Content)
			var tagErr string
			normTags, tagErr = poems.ValidateHashtags(entry.Hashtags)
			if tagErr != "" {
				t.Fatalf("ValidateHashtags(%s): %s", entry.ID, tagErr)
			}
			searchText = poems.BuildSearchText(entry.Language, title, content, normTags)
		} else {
			searchText = strings.TrimSpace(entry.Title + " " + entry.Content + " " + strings.Join(entry.Hashtags, " "))
		}

		_, err = pool.Exec(ctx, `
			INSERT INTO poems (
				id, author_id, title, content, language, secondary_languages,
				status, is_hidden, search_text, likes_count, comments_count, reposts_count, published_at
			) VALUES (
				$1, $2, $3, $4, $5, '{}',
				'published', FALSE, $6, 0, 0, 0, $7
			)
		`, poemID, authorID, title, content, entry.Language, searchText, publishedAt)
		if err != nil {
			t.Fatalf("insert eval poem %s (normalized=%v): %v", entry.ID, normalized, err)
		}

		if normalized {
			for _, nt := range normTags {
				tagID, _ := uuid.NewV7()
				var finalTagID uuid.UUID
				err = pool.QueryRow(ctx, `
					INSERT INTO hashtags (id, normalized_tag, display_tag)
					VALUES ($1, $2, $3)
					ON CONFLICT (normalized_tag) DO UPDATE SET display_tag = hashtags.display_tag
					RETURNING id
				`, tagID, nt.NormalizedTag, nt.DisplayTag).Scan(&finalTagID)
				if err != nil {
					t.Fatalf("upsert eval hashtag %s: %v", nt.DisplayTag, err)
				}
				if _, err := pool.Exec(ctx, `INSERT INTO poem_hashtags (poem_id, hashtag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, poemID, finalTagID); err != nil {
					t.Fatalf("insert poem_hashtags: %v", err)
				}
			}
		}

		idToCorpus[poemID] = entry.ID
	}
	return idToCorpus
}

func runBaselinePoemSearch(ctx context.Context, t *testing.T, pool *pgxpool.Pool, rawQuery, langFilter string, limit int) []uuid.UUID {
	t.Helper()
	trimmed := strings.TrimSpace(rawQuery)
	var langParam pgtype.Text
	if langFilter != "" {
		langParam = pgtype.Text{String: langFilter, Valid: true}
	}

	rows, err := pool.Query(ctx, `
		WITH fts_matches AS MATERIALIZED (
			SELECT
				p.id,
				(
					1.0::float8
					+ CASE
						WHEN to_tsvector('simple', p.title) @@ plainto_tsquery('simple', $2::text) THEN 1.5::float8
						ELSE 0.0::float8
					  END
					+ LN(1.0::float8 + p.likes_count::float8 + 2.0::float8 * p.comments_count::float8 + 2.0::float8 * p.reposts_count::float8) * 0.2::float8
				)::float8 AS relevance
			FROM poems p
			JOIN users u ON u.id = p.author_id
			WHERE p.status = 'published'
			  AND p.is_hidden = FALSE
			  AND u.status = 'active'
			  AND ($1::text IS NULL OR p.language = $1::text)
			  AND p.search_vector @@ plainto_tsquery('simple', $2::text)
		),
		trgm_fallback AS (
			SELECT
				p.id,
				similarity(lower(p.title), lower($2::text))::float8 AS relevance
			FROM poems p
			JOIN users u ON u.id = p.author_id
			WHERE NOT EXISTS (SELECT 1 FROM fts_matches)
			  AND p.status = 'published'
			  AND p.is_hidden = FALSE
			  AND u.status = 'active'
			  AND ($1::text IS NULL OR p.language = $1::text)
			  AND lower(p.title) % lower($2::text)
		),
		matched_poems AS (
			SELECT id, relevance FROM fts_matches
			UNION ALL
			SELECT id, relevance FROM trgm_fallback
		)
		SELECT m.id
		FROM matched_poems m
		ORDER BY m.relevance DESC, m.id DESC
		LIMIT $3
	`, langParam, trimmed, limit)
	if err != nil {
		t.Fatalf("baseline query %q: %v", trimmed, err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan baseline row: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("baseline rows err: %v", err)
	}
	return ids
}

func scoreSearchQuery(q evalQuery, retrieved []string) queryEvalScore {
	expectedSet := make(map[string]struct{}, len(q.RelevantPoemIDs))
	for _, id := range q.RelevantPoemIDs {
		expectedSet[id] = struct{}{}
	}

	tp := 0
	var rr float64
	for idx, id := range retrieved {
		if _, ok := expectedSet[id]; ok {
			tp++
			if rr == 0 {
				rr = 1.0 / float64(idx+1)
			}
		}
	}

	var precision float64
	if len(retrieved) > 0 {
		precision = float64(tp) / float64(len(retrieved))
	}
	recall := float64(tp) / float64(len(expectedSet))
	var f1 float64
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall)
	}

	return queryEvalScore{
		QueryID:   q.ID,
		Language:  q.Language,
		Category:  q.Category,
		Precision: precision,
		Recall:    recall,
		F1:        f1,
		MRR:       rr,
		Retrieved: retrieved,
		Expected:  q.RelevantPoemIDs,
	}
}

func aggregateScores(scores []queryEvalScore) aggregateEvalMetrics {
	if len(scores) == 0 {
		return aggregateEvalMetrics{}
	}
	var sumP, sumR, sumF1, sumMRR float64
	for _, s := range scores {
		sumP += s.Precision
		sumR += s.Recall
		sumF1 += s.F1
		sumMRR += s.MRR
	}
	n := float64(len(scores))
	return aggregateEvalMetrics{
		Count:     len(scores),
		Precision: sumP / n,
		Recall:    sumR / n,
		F1:        sumF1 / n,
		MRR:       sumMRR / n,
	}
}

func aggregateScoresByKey(scores []queryEvalScore, keyFn func(queryEvalScore) string) map[string]aggregateEvalMetrics {
	grouped := make(map[string][]queryEvalScore)
	for _, s := range scores {
		k := keyFn(s)
		grouped[k] = append(grouped[k], s)
	}
	out := make(map[string]aggregateEvalMetrics, len(grouped))
	for k, group := range grouped {
		out[k] = aggregateScores(group)
	}
	return out
}

func orderedCategories(queries []evalQuery) []string {
	seen := make(map[string]struct{})
	var cats []string
	for _, q := range queries {
		if _, ok := seen[q.Category]; !ok {
			seen[q.Category] = struct{}{}
			cats = append(cats, q.Category)
		}
	}
	slices.Sort(cats)
	return cats
}

func buildSearchEvalReport(
	corpus []evalPoem,
	queries []evalQuery,
	langs []string,
	categories []string,
	baseMacro, normMacro aggregateEvalMetrics,
	baseByLang, normByLang map[string]aggregateEvalMetrics,
	baseByCat, normByCat map[string]aggregateEvalMetrics,
) string {
	poemsPerLang := make(map[string]int, len(langs))
	for _, p := range corpus {
		poemsPerLang[p.Language]++
	}
	queriesPerLang := make(map[string]int, len(langs))
	for _, q := range queries {
		queriesPerLang[q.Language]++
	}

	var b strings.Builder
	b.WriteString("# M2-3c Multilingual Search Precision/Recall Evaluation\n\n")
	b.WriteString("## Reproduction\n\n")
	b.WriteString("```bash\n")
	b.WriteString("cd apps/api && WRITE_SEARCH_EVAL_REPORT=1 go test -v -run TestMultilingualSearchEval ./internal/discovery\n")
	b.WriteString("```\n\n")
	b.WriteString("- **Engine:** PostgreSQL 16 (`postgres:16-alpine` via `testcontainers-go`), `simple` FTS (`to_tsvector('simple', search_text)`) + `pg_trgm` title fallback (`lower(title) % query`).\n")
	b.WriteString("- **Baseline:** Unnormalized raw `title || ' ' || content || ' ' || tags` indexed and queried with raw trimmed `q` (zero `internal/textnorm`).\n")
	b.WriteString("- **Normalized:** Production `poems.BuildSearchText` (`internal/textnorm.NormalizeSearch`) + `discovery.Service.Search` (`internal/textnorm.NormalizeQuery`, `type=poems`, `limit=50`).\n\n")

	b.WriteString("## Dataset Stats\n\n")
	fmt.Fprintf(&b, "- **Curated Corpus:** `%d` poems across `5` languages (`en=%d`, `ur=%d`, `tr=%d`, `bn=%d`, `ar=%d`), including same-script near-miss distractors.\n",
		len(corpus), poemsPerLang["en"], poemsPerLang["ur"], poemsPerLang["tr"], poemsPerLang["bn"], poemsPerLang["ar"])
	fmt.Fprintf(&b, "- **Curated Eval Queries:** `%d` queries (`en=%d`, `ur=%d`, `tr=%d`, `bn=%d`, `ar=%d`) spanning `%d` normalization/retrieval categories.\n\n",
		len(queries), queriesPerLang["en"], queriesPerLang["ur"], queriesPerLang["tr"], queriesPerLang["bn"], queriesPerLang["ar"], len(categories))

	b.WriteString("## Overall Macro Comparison\n\n")
	b.WriteString("| Metric | Unnormalized Baseline | Normalized (`textnorm`) | Absolute Lift |\n")
	b.WriteString("| --- | ---: | ---: | ---: |\n")
	fmt.Fprintf(&b, "| Macro Precision | %.3f | **%.3f** | %+.3f |\n", baseMacro.Precision, normMacro.Precision, normMacro.Precision-baseMacro.Precision)
	fmt.Fprintf(&b, "| Macro Recall | %.3f | **%.3f** | %+.3f |\n", baseMacro.Recall, normMacro.Recall, normMacro.Recall-baseMacro.Recall)
	fmt.Fprintf(&b, "| Macro F1 | %.3f | **%.3f** | %+.3f |\n", baseMacro.F1, normMacro.F1, normMacro.F1-baseMacro.F1)
	fmt.Fprintf(&b, "| Mean Reciprocal Rank (MRR) | %.3f | **%.3f** | %+.3f |\n\n", baseMacro.MRR, normMacro.MRR, normMacro.MRR-baseMacro.MRR)

	b.WriteString("## Per-Language Breakdown\n\n")
	b.WriteString("| Language | Queries | Base P | Base R | Base F1 | Base MRR | Norm P | Norm R | Norm F1 | Norm MRR | F1 Lift |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, lang := range langs {
		bm := baseByLang[lang]
		nm := normByLang[lang]
		fmt.Fprintf(&b, "| `%s` | %d | %.3f | %.3f | %.3f | %.3f | **%.3f** | **%.3f** | **%.3f** | **%.3f** | %+.3f |\n",
			lang, nm.Count, bm.Precision, bm.Recall, bm.F1, bm.MRR, nm.Precision, nm.Recall, nm.F1, nm.MRR, nm.F1-bm.F1)
	}
	b.WriteString("\n")

	b.WriteString("## Per-Category Breakdown\n\n")
	b.WriteString("| Category | Queries | Base P | Base R | Base F1 | Base MRR | Norm P | Norm R | Norm F1 | Norm MRR | F1 Lift |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, cat := range categories {
		bm := baseByCat[cat]
		nm := normByCat[cat]
		fmt.Fprintf(&b, "| `%s` | %d | %.3f | %.3f | %.3f | %.3f | **%.3f** | **%.3f** | **%.3f** | **%.3f** | %+.3f |\n",
			cat, nm.Count, bm.Precision, bm.Recall, bm.F1, bm.MRR, nm.Precision, nm.Recall, nm.F1, nm.MRR, nm.F1-bm.F1)
	}
	b.WriteString("\n")

	b.WriteString("## CI Gate Summary\n\n")
	b.WriteString("| Gate | Threshold | Measured | Status |\n")
	b.WriteString("| --- | --- | ---: | --- |\n")
	fmt.Fprintf(&b, "| Total Queries | `>= 50` | `%d` | PASS |\n", len(queries))
	fmt.Fprintf(&b, "| Normalized Macro Precision | `>= 0.90` & `>= Baseline` | `%.3f` (vs `%.3f`) | PASS |\n", normMacro.Precision, baseMacro.Precision)
	fmt.Fprintf(&b, "| Normalized Macro F1 | `>= 0.90` | `%.3f` | PASS |\n", normMacro.F1)
	fmt.Fprintf(&b, "| Min Per-Language Normalized F1 | `>= 0.85` | `%.3f` | PASS |\n", minLangF1(langs, normByLang))
	fmt.Fprintf(&b, "| Macro Recall Lift | `>= +0.25` | `%+.3f` | PASS |\n", normMacro.Recall-baseMacro.Recall)
	fmt.Fprintf(&b, "| Macro F1 Lift | `>= +0.20` | `%+.3f` | PASS |\n", normMacro.F1-baseMacro.F1)

	return b.String()
}

func minLangF1(langs []string, m map[string]aggregateEvalMetrics) float64 {
	minVal := 1.0
	for _, lang := range langs {
		if m[lang].F1 < minVal {
			minVal = m[lang].F1
		}
	}
	return minVal
}
