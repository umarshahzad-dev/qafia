# M2-3b Scale Load Benchmark Results (`100k` Poems / `5k` Users)

## Environment & Dataset

- **Date:** 2026-12-18
- **Stack:** Docker Compose (`postgres:16-alpine`, `redis:7-alpine`, Go 1.26 `api`/`worker` containers, `grafana/k6:latest`) on Windows Docker Desktop (`4` vCPUs allocated to Linux VM, `7,837 MB` total VM memory, Postgres `shared_buffers=128MB`, `work_mem=4MB`, `max_connections=100`).
- **Dataset (`cmd/seed --reset --users 5000 --poems 100000 --seed 42`):**
  - `users`: `5,000` (balanced across `en`, `ur`, `tr`, `bn`, `ar`)
  - `poems`: `100,000` (`95,000` published non-hidden, `3,000` drafts, `1,000` archived, `1,000` hidden; `40%` within 30d window, `60%` 31d–180d)
  - `hashtags`: `196`, `poem_hashtags`: `299,990`
  - `follows`: `50,000`, `blocks`: `2,500`, `poem_likes`: `300,000`, `reposts`: `40,000`, `comments`: `100,000`
- **Auth Pool (`cmd/bench tokens`):** `200` balanced active user HS256 JWTs (`40` per language) verified against `GET /api/v1/auth/me` (`200 OK`).

---

## Tuning Summary (Baseline -> Final)

Baseline 100k measurements missed the `For You` (`p95 < 100ms`) and `Search` (`p95 < 150ms`) SLAs due to five measured bottlenecks:

1. **Numeric `POWER()` & correlated `OR` block `SubPlan` (`For You` & `ExplorePopular`):** PostgreSQL evaluated arbitrary-precision `numeric` `POWER()` on `38,064`–`95,000` rows and re-ran `SubPlan 1` (`blocks` `OR`) per row (`152k`–`380k` buffer hits). Fixed by casting all ranking arithmetic to `float8` and materializing viewer blocks / splitting `OR` into separate `NOT EXISTS` clauses.
2. **Wide heap scans & `pgx` Generic Plan misestimation (`For You`):** Scanning `poems` heap pages touched `19,333` heap blocks, and after 5 prepared executions `pgx` switched to a Generic Plan that estimated `473` rows for two-sided `$anchor_ts` bounds, falling back to a `76k`-buffer `Nested Loop` over `users`. Fixed via covering partial indexes (`000003_discovery_benchmark_indexes.up.sql`: `idx_poems_for_you_hot_cover`, `idx_poems_for_you_lang_cover`, `idx_poems_for_you_eng20_cover`, `idx_poems_for_you_eng80_cover`, `idx_users_active_id`, `idx_users_suspended_id`) and `ListForYouHotPoemsFast` (exact 3-bucket upper-bound pruning for `rank_score >= 1.5` with automatic fallback to full 30-day `ListForYouHotPoems`).
3. **TOAST detoasting & unconditional trigram scan (`SearchPoems`):** Unconditional `OR p.search_text % norm_query` triggered `12k`–`26k` GIN trigram candidates (`18,730` heap blocks = `2.44s` standalone / `15.41s` under 20 VUs for poet-name queries like `"clara"`), and `ts_rank_cd(search_vector)` + `similarity(search_text)` detoasted `search_vector` (`1,094B` avg) and `search_text` (`509B` avg) on every FTS hit (`5,648` Urdu rows = `1.26s`). Fixed by gating `trgm_fallback` on `NOT EXISTS (SELECT 1 FROM fts_matches)` against `idx_poems_title_trgm` (`lower(title) gin_trgm_ops`) and scoring `fts_matches` using inline non-TOASTed `title` + engagement metrics.
4. **Client DB pool saturation:** `pgxpool` defaulted to `MaxConns = 4` inside the 4-vCPU container, queuing 20 concurrent VUs. Raised `pgxpool` minimum `MaxConns` to `25` in `apps/api/internal/platform/db.go`.
5. **Warmup scenario overlap in `k6`:** Adjusted `warmup` ramp-down (`9s` ramp + `1s` ramp-down before `sustained_auth` at `11s`) so peak concurrent VUs remained strictly `20` during sustained measurement.

---

## `EXPLAIN (ANALYZE, BUFFERS)` Comparison (`100,000` Poems)

| Query | Tier | Baseline Exec (ms) | Tuned Exec (ms) | Speedup | Tuned Shared Hit / Read | Tuned Scans | Disallowed Seq Scans |
| --- | --- | ---: | ---: | ---: | ---: | --- | --- |
| `For You (hot page 1)` | gated | 1290.02 | **3.50** | 368.6x | 43 / 0 | Index Only Scan | none |
| `For You (hot page 2 cursor)` | gated | 2366.13 | **4.89** | 483.9x | 43 / 0 | Index Only Scan | none |
| `For You (lang=ur)` | gated | 323.85 | **1.20** | 269.9x | 20 / 13 | Index Only Scan | none |
| `SearchPoems (en)` | gated | 2285.78 | **32.24** | 70.9x | 1827 / 797 | Bitmap Heap/Index, Index Only | none |
| `SearchPoems (ur)` | gated | 2672.62 | **131.53** | 20.3x | 11671 / 5297 | Bitmap Heap/Index, Index Only | none |
| `SearchPoems (tr İ/ı)` | gated | 2525.36 | **49.17** | 51.4x | 4388 / 1359 | Bitmap Heap/Index, Index Only | none |
| `SearchPoems (bn)` | gated | 2782.06 | **5.69** | 488.9x | 968 / 102 | Bitmap Heap/Index, Index Only | none |
| `SearchPoems (ar diacritics)` | gated | 1444.21 | **7.61** | 189.8x | 774 / 243 | Bitmap Heap/Index, Index Only | none |
| `SearchUsers (prefix/trgm)` | gated | 1.46 | **3.67** | — | 368 / 35 | Bitmap Heap/Index, Index Only, Seq (`media_assets`) | none |
| `FollowingFeed (info)` | info | 7.60 | **19.11** | — | 2258 / 937 | Index Only, Index, Bitmap | none |
| `ExplorePopular (info)` | info | 3154.01 | **64.43** | 49.0x | 101 / 870 | Index Only Scan | none |
| `ExploreRecent (info)` | info | 0.40 | **0.28** | 1.4x | 131 / 0 | Index Only, Bitmap, Index | none |

---

## `k6` Concurrent Load Results (`20` VUs, `60s` Sustained + Warmup)

### Before Tuning (Initial Tuned-`EXPLAIN` Run Before Pool/Pruning/Title-Trgm Fixes)

| Suite | Total Reqs | RPS | `p50` | `p90` | `p95` | `p99` | `max` | Error Rate | `429` / `5xx` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `for-you.js` (initial `MaxConns=4`, unpruned) | 1,465 | 20.48 | 685.56ms | 924.66ms | 1.02s | 1.13s | 1.54s | 0.00% | 0 / 0 |
| `search.js` (pre-`title_trgm` fallback) | 507 | 6.56 | 307.25ms | 10.86s | 15.41s | 21.19s | 22.83s | 0.00% | 0 / 0 |

### Final Passing Run (`make bench`, Exit Code `0`)

| Suite | SLA Target | Total Reqs | RPS | `p50` | `p90` | `p95` | `p99` | `max` | Error Rate | `429` / `5xx` | Status |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `for-you.js` (all scenarios) | `p95 < 100ms` | 4,423 | 61.55 | **15.00ms** | **26.08ms** | **33.60ms** | **71.39ms** | 212.41ms | 0.00% | 0 / 0 | **PASS** |
| `for-you.js` (`sustained_auth`) | `p95 < 100ms` | — | — | **14.92ms** | **25.82ms** | **32.86ms** | **69.36ms** | 212.41ms | 0.00% | 0 / 0 | **PASS** |
| `search.js` (all scenarios) | `p95 < 150ms` | 4,104 | 57.53 | **27.68ms** | **72.95ms** | **88.54ms** | **148.74ms** | 263.87ms | 0.00% | 0 / 0 | **PASS** |
| `search.js` (`sustained_auth`) | `p95 < 150ms` | — | — | **27.81ms** | **72.66ms** | **86.94ms** | **144.88ms** | 251.48ms | 0.00% | 0 / 0 | **PASS** |

- All `4,423` checks in `for-you.js` (`for-you page1 200`, `for-you page2 200`, `for-you lang 200`, `for-you guest 200` at `30 req/min`) and all `4,104` checks in `search.js` (`search 200` across `en`, `ur`, `tr`, `bn`, `ar` for `type=poems` and `type=all`) succeeded (`100.00%`).
