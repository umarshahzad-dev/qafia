# M2-3c Multilingual Search Precision/Recall Evaluation

## Reproduction

```bash
cd apps/api && WRITE_SEARCH_EVAL_REPORT=1 go test -v -run TestMultilingualSearchEval ./internal/discovery
```

- **Engine:** PostgreSQL 16 (`postgres:16-alpine` via `testcontainers-go`), `simple` FTS (`to_tsvector('simple', search_text)`) + `pg_trgm` title fallback (`lower(title) % query`).
- **Baseline:** Unnormalized raw `title || ' ' || content || ' ' || tags` indexed and queried with raw trimmed `q` (zero `internal/textnorm`).
- **Normalized:** Production `poems.BuildSearchText` (`internal/textnorm.NormalizeSearch`) + `discovery.Service.Search` (`internal/textnorm.NormalizeQuery`, `type=poems`, `limit=50`).

## Dataset Stats

- **Curated Corpus:** `60` poems across `5` languages (`en=12`, `ur=12`, `tr=12`, `bn=12`, `ar=12`), including same-script near-miss distractors.
- **Curated Eval Queries:** `60` queries (`en=12`, `ur=12`, `tr=12`, `bn=12`, `ar=12`) spanning `8` normalization/retrieval categories.

## Overall Macro Comparison

| Metric | Unnormalized Baseline | Normalized (`textnorm`) | Absolute Lift |
| --- | ---: | ---: | ---: |
| Macro Precision | 0.367 | **1.000** | +0.633 |
| Macro Recall | 0.367 | **1.000** | +0.633 |
| Macro F1 | 0.367 | **1.000** | +0.633 |
| Mean Reciprocal Rank (MRR) | 0.367 | **1.000** | +0.633 |

## Per-Language Breakdown

| Language | Queries | Base P | Base R | Base F1 | Base MRR | Norm P | Norm R | Norm F1 | Norm MRR | F1 Lift |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `en` | 12 | 0.583 | 0.583 | 0.583 | 0.583 | **1.000** | **1.000** | **1.000** | **1.000** | +0.417 |
| `ur` | 12 | 0.417 | 0.417 | 0.417 | 0.417 | **1.000** | **1.000** | **1.000** | **1.000** | +0.583 |
| `tr` | 12 | 0.500 | 0.500 | 0.500 | 0.500 | **1.000** | **1.000** | **1.000** | **1.000** | +0.500 |
| `bn` | 12 | 0.167 | 0.167 | 0.167 | 0.167 | **1.000** | **1.000** | **1.000** | **1.000** | +0.833 |
| `ar` | 12 | 0.167 | 0.167 | 0.167 | 0.167 | **1.000** | **1.000** | **1.000** | **1.000** | +0.833 |

## Per-Category Breakdown

| Category | Queries | Base P | Base R | Base F1 | Base MRR | Norm P | Norm R | Norm F1 | Norm MRR | F1 Lift |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `arabic_urdu_fold` | 8 | 0.250 | 0.250 | 0.250 | 0.250 | **1.000** | **1.000** | **1.000** | **1.000** | +0.750 |
| `bengali_nukta_zwj` | 6 | 0.000 | 0.000 | 0.000 | 0.000 | **1.000** | **1.000** | **1.000** | **1.000** | +1.000 |
| `diacritics` | 12 | 0.167 | 0.167 | 0.167 | 0.167 | **1.000** | **1.000** | **1.000** | **1.000** | +0.833 |
| `exact_control` | 6 | 1.000 | 1.000 | 1.000 | 1.000 | **1.000** | **1.000** | **1.000** | **1.000** | +0.000 |
| `hashtag` | 9 | 0.111 | 0.111 | 0.111 | 0.111 | **1.000** | **1.000** | **1.000** | **1.000** | +0.889 |
| `turkish_case_fold` | 5 | 0.600 | 0.600 | 0.600 | 0.600 | **1.000** | **1.000** | **1.000** | **1.000** | +0.400 |
| `typo_fallback` | 5 | 1.000 | 1.000 | 1.000 | 1.000 | **1.000** | **1.000** | **1.000** | **1.000** | +0.000 |
| `unicode_nfc` | 9 | 0.333 | 0.333 | 0.333 | 0.333 | **1.000** | **1.000** | **1.000** | **1.000** | +0.667 |

## CI Gate Summary

| Gate | Threshold | Measured | Status |
| --- | --- | ---: | --- |
| Total Queries | `>= 50` | `60` | PASS |
| Normalized Macro Precision | `>= 0.90` & `>= Baseline` | `1.000` (vs `0.367`) | PASS |
| Normalized Macro F1 | `>= 0.90` | `1.000` | PASS |
| Min Per-Language Normalized F1 | `>= 0.85` | `1.000` | PASS |
| Macro Recall Lift | `>= +0.25` | `+0.633` | PASS |
| Macro F1 Lift | `>= +0.20` | `+0.633` | PASS |
