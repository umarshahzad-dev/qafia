# M2-3c — Multilingual Search Precision/Recall Eval

## 1. Assumptions
- **Execution model:** Automated Go integration test (`internal/discovery/search_eval_test.go`) against real PostgreSQL 16 via `testcontainers-go`, running automatically in `make check` / CI (mirroring `internal/prosody/eval_test.go`).
- **Report generation:** Opt-in env flag (`WRITE_SEARCH_EVAL_REPORT=1`) inside the test regenerates `benchmarks/search-eval.md` directly from measured test output so numbers are 100% reproducible.
- **Unnormalized baseline:** Apples-to-apples ablation using the identical PostgreSQL 16 `SearchPoems` query structure (`to_tsvector('simple', raw_title || ' ' || raw_content || ' ' || raw_tags) @@ plainto_tsquery('simple', raw_query)` + `lower(title) % lower(raw_query)` trigram fallback) with **zero `internal/textnorm`** at index or query time.
- **Production code scope:** Eval-only by default; surgical fixes in `internal/textnorm` are permitted only if the curated eval exposes a genuine normalization bug. Zero DB schema, migration, OpenAPI, or UI changes.
- **Self-contained corpus:** Curated JSON fixtures (`>= 50` poems across `en`, `ur`, `tr`, `bn`, `ar`) include near-miss hard-negative distractors per language so both Precision and Recall are meaningfully tested without coupling to the 100k synthetic seeder.

## 2. Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| `R1` | Curated 5-language poem corpus with hard-negative distractors | `apps/api/internal/discovery/testdata/search_eval/corpus.json` contains `>= 50` poems (`>= 10` per language: `en`, `ur`, `tr`, `bn`, `ar`), each with stable `id`, `language`, `title`, `content`, and optional `hashtags`. Includes near-miss distractors (same script, overlapping non-target vocabulary) and realistic normalization cases (Unicode NFD/NFC accents, Turkish `İ/ı` & `ğ/ş/ç/ö/ü`, Arabic/Urdu harakat/tatweel/Alef/Yeh/Kaf/Heh variants, Bengali ZWJ/ZWNJ & precomposed/decomposed Nukta). |
| `R2` | Curated `>= 50`-query multilingual eval set | `apps/api/internal/discovery/testdata/search_eval/queries.json` contains `60` queries (`12` per language across `en`, `ur`, `tr`, `bn`, `ar`), each with `id`, `language`, `query`, `langFilter` (optional), `category` (`diacritics`, `turkish_case_fold`, `arabic_urdu_fold`, `bengali_nukta_zwj`, `unicode_nfc`, `hashtag`, `exact_control`, `typo_fallback`), and non-empty `relevantPoemIds`. |
| `R3` | Apples-to-apples normalized vs. unnormalized Postgres harness | `apps/api/internal/discovery/search_eval_test.go` spins up PostgreSQL 16 via `testcontainers-go`, applies migrations, seeds `corpus.json` using `poems.BuildSearchText` for the normalized run (queried via `discovery.Service.Search` with `type=poems`, `limit=50`) and raw `title \|\| ' ' \|\| content \|\| ' ' \|\| tags` for the baseline run (queried via equivalent unnormalized SQL with raw trimmed query). |
| `R4` | Quantitative metrics & CI regression gates | Computes per-query, per-language (`en`, `ur`, `tr`, `bn`, `ar`), per-category, and macro **Precision, Recall, F1, and MRR** for both baseline and normalized runs, logs a structured comparison table, and fails CI if: total queries `< 50`; normalized macro F1 `< 0.90`; any language normalized F1 `< 0.85`; macro Recall lift `< +0.25`; macro F1 lift `< +0.20`; or normalized macro Precision `< 0.90` or `<` baseline macro Precision. |
| `R5` | Checked-in benchmark report | `benchmarks/search-eval.md` records dataset stats, baseline vs. normalized Precision/Recall/F1/MRR tables (overall, per language, per category), and the exact reproduction command (`WRITE_SEARCH_EVAL_REPORT=1 go test -v -run TestMultilingualSearchEval ./internal/discovery`). |

## 3. Non-Goals
- User/author search evaluation (`type=users`).
- 100k-scale latency benchmarking (already verified in `M2-3b`).
- New PostgreSQL migrations, indexes, `sqlc` queries, or OpenAPI schema changes.
- New Go or npm dependencies, or any `apps/web` UI changes.

## 4. Ordered Implementation Plan

1. **Create curated corpus fixture** — `apps/api/internal/discovery/testdata/search_eval/corpus.json`
   - Author `>= 50` realistic multilingual poems (`>= 10` each for `en`, `ur`, `tr`, `bn`, `ar`) with hashtags and hard-negative distractors.
2. **Create curated query fixture** — `apps/api/internal/discovery/testdata/search_eval/queries.json`
   - Author `60` labeled queries (`12` per language) spanning all required script/normalization categories and exact-match controls, referencing `corpus.json` IDs.
3. **Implement PostgreSQL eval harness & report writer** — `apps/api/internal/discovery/search_eval_test.go`
   - Load and validate fixtures (`>= 50` poems, `>= 50` queries, valid `relevantPoemIds`).
   - Run migrations in `testcontainers-go` Postgres 16; insert corpus poems with normalized `search_text` (`poems.BuildSearchText`) and evaluate via `discovery.Service.Search`.
   - Evaluate the apples-to-apples unnormalized SQL baseline (`to_tsvector('simple', raw_text)` + `lower(title) % lower(raw_query)` fallback) on the same corpus.
   - Compute per-language, per-category, and macro Precision, Recall, F1, and MRR; enforce `R4` CI gates; write `benchmarks/search-eval.md` when `WRITE_SEARCH_EVAL_REPORT=1`.
   - If eval uncovers a genuine bug in `apps/api/internal/textnorm/`, apply a surgical fix with unit test coverage (keeping `internal/textnorm` pure Go with zero DB/network imports).
4. **Generate & verify benchmark report** — `benchmarks/search-eval.md`
   - Run harness with `WRITE_SEARCH_EVAL_REPORT=1` to produce the checked-in report.
5. **Update codebase map** — `specs/codebase-map.md`
   - Add `search-eval.md` to the `Benchmarks` row (`benchmarks/`).

## 5. Verification Checklist

- **Targeted iteration check:**
  - `cd apps/api && WRITE_SEARCH_EVAL_REPORT=1 go test -v -race -run TestMultilingualSearchEval ./internal/discovery`
  - `cd apps/api && go test -race ./internal/textnorm ./internal/discovery`
- **Final gate:**
  - `GOFLAGS='-p=2' make check` (runs `golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`).
- **Runtime / MCP smoke check:** **Not warranted** — pure Go `testcontainers-go` eval harness + `benchmarks/search-eval.md` report with zero HTTP/UI/runtime changes. Eligible for `/spec-build --closeout`.
- **Manual checks:** None beyond reviewing the generated Precision/Recall/F1/MRR tables in `benchmarks/search-eval.md`.
