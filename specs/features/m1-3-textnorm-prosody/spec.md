# M1-3 — Pure Go Text Normalizer & Prosody Engine

> Feature branch: `feat/m1-3-textnorm-prosody`

## 1. Assumptions, Requirements & Non-Goals

### Assumptions & Locked Decisions
- **Zero new external deps:** Promote already-present indirect `golang.org/x/text` (`v0.45.0` in `apps/api/go.mod`) to direct require for `golang.org/x/text/unicode/norm` (Unicode NFC); all other logic uses Go stdlib only.
- **Strict pure-Go boundary:** Neither `internal/textnorm` nor `internal/prosody` imports DB, Redis, network, HTTP, or `internal/platform` packages (enforced by a `go/parser` import-guard test).
- **Result schema (1A):** Keep flat optional `omitempty` fields on `prosody.Result` and `prosody.Meter`; `ar` returns a graceful minimal M1 fallback (`meter.system = "pending_m2"`).
- **Language detector tie-breaking (2A):** `DetectLanguage` uses Unicode script counts plus Urdu/Turkish script-marker and stopword tie-breakers, returning `{ Language, Confidence, Script }`.
- **Search normalization (3A):** Write-time `NormalizeSearch` emits lowered tokens plus ASCII-folded Turkish companion tokens; query-time `NormalizeQuery` emits one folded token per word (avoiding `plainto_tsquery` AND-duplication) using the same script-aware rules so language-agnostic queries match indexed `search_text`.
- **Evaluation corpus & gates (4A):** 64 hand-labeled poems (16 per language: `en`, `ur`, `tr`, `bn`; public-domain classical + clean original test poems including free verse). CI fails if per-language rhyme-pair F1 `< 0.80`, macro F1 `< 0.85`, or per-language feature accuracy `< 0.80`.

### Requirements

| ID | Requirement | Measurable Pass / Fail Criterion |
| --- | --- | --- |
| **R1** | 5-language text normalization (`internal/textnorm`) | `NormalizeNFC`, `NormalizeSearch(lang, text)`, `NormalizeQuery(lang, query)`, `NormalizeTag(tag)`, and `NormalizeForProsody(lang, text)` pass table-driven unit tests: Unicode NFC + whitespace collapse; `tr` `İ→i`/`I→ı` + ASCII companion tokens (`ı/ğ/ş/ç/ö/ü`); `ar`/`ur` diacritic (`\u064B-\u065F`, `\u0670`) & tatweel (`\u0640`) stripping + Alef (`أ إ آ ٱ→ا`), Yeh (`ي ى ی ے→ي`), Kaf (`ك→ک`), Heh/Teh Marbuta (`ة ه ہ ۀ→ه`) folding (while `NormalizeForProsody("ur", ...)` keeps `ی` and `ے` distinct); `bn` ZWJ/ZWNJ (`\u200C`/`\u200D`) strip + Nukta folding (`য়→য`, `ড়→র`, `ঢ়→ঢ`); `NormalizeTag` outputs lowercase normalized tag (`1..30` runes, leading `#` stripped). |
| **R2** | Deterministic script & language detector (`internal/textnorm`) | `DetectLanguage(text) Detection` (`Language`, `Confidence`, `Script`) classifies `en`, `ur`, `bn`, `tr`, `ar` from Unicode block counts + Urdu/Turkish marker & stopword tie-breakers; empty/symbol-only input returns `{en, 0, unknown}`; mixed-script and ambiguous inputs pass deterministic unit tests. |
| **R3** | Deterministic prosody engine (`internal/prosody`) | `Analyze(lang, content) Result` produces valid JSONB-serializable output for `en`, `ur`, `tr`, `bn` (and graceful `pending_m2` fallback for `ar`) without panicking on empty/1-line/malformed inputs: `en` stanza/rhyme grouping + vowel-cluster syllable counts; `ur` *radif*, *qafia* stems, *matla* flag + syllable estimate; `tr` exact vowel-count *hece* (`7/8/11/14` + *durak* caesura hint) + *redif*/*uyak* split using Turkish `İ/ı` casing; `bn` rhyme scheme + *matra*/syllable pattern (`payar`, `tripadi`, `aksharbritta`, `free`). |
| **R4** | Labeled prosody evaluation corpus in CI (`>= 60` poems) | `internal/prosody/testdata/corpus_{en,ur,tr,bn}.json` contains 64 labeled poems (`16` per language, covering rhymed forms and free verse). `TestProsodyCorpusEvaluation` logs per-language and macro Precision, Recall, F1, and feature accuracy and fails if any language rhyme-pair F1 `< 0.80`, macro F1 `< 0.85`, or feature accuracy `< 0.80`. |
| **R5** | Latency & package-isolation invariants | Single-poem `Analyze` + `NormalizeSearch` completes in `< 5ms` on realistic poems (up to `15,000` chars) verified by benchmark + latency test; `go/parser` import-guard tests fail if `internal/textnorm` or `internal/prosody` imports any DB, Redis, network, HTTP, or `internal/platform` package. |

### Non-Goals
- HTTP endpoints (`POST /poems/detect-language`, `POST /poems`) and DB persistence (M1-4a).
- Arabic (`ar`) classical *qafiya* / *rawi* prosody module (M2).
- External phonetic dictionaries (CMUdict) or ML/LLM dependencies.
- Persian (`fa`) support or Web UI components.

---

## 2. Package Contracts & Ordered Implementation Plan

### Public Go Contracts

```go
// apps/api/internal/textnorm
const (
    LangEN = "en"
    LangUR = "ur"
    LangTR = "tr"
    LangBN = "bn"
    LangAR = "ar"
)

type Detection struct {
    Language   string  `json:"language"`
    Confidence float64 `json:"confidence"`
    Script     string  `json:"script"` // "latin" | "arabic" | "bengali" | "unknown"
}

func NormalizeNFC(s string) string
func CollapseWhitespace(s string) string
func LowerTurkish(s string) string
func FoldTurkishASCII(s string) string
func NormalizeSearch(lang, text string) string
func NormalizeQuery(lang, query string) string
func NormalizeTag(tag string) string
func NormalizeForProsody(lang, text string) string
func DetectLanguage(text string) Detection
```

```go
// apps/api/internal/prosody
type Meter struct {
    System           string `json:"system"`                     // "syllable_rhyme" | "radif_qafia" | "hece" | "matra" | "pending_m2"
    Pattern          string `json:"pattern,omitempty"`          // e.g. "11", "14", "payar", "tripadi", "free"
    Caesura          string `json:"caesura,omitempty"`          // e.g. "6+5", "4+4+3", "7+7"
    SyllablesPerLine []int  `json:"syllablesPerLine,omitempty"`
}

type Result struct {
    Language    string   `json:"language"`
    LineCount   int      `json:"lineCount"`
    StanzaCount int      `json:"stanzaCount"`
    RhymeScheme string   `json:"rhymeScheme"`
    FormHint    string   `json:"formHint,omitempty"`   // e.g. "ghazal", "hece_11", "payar", "quatrain", "free"
    Radif       string   `json:"radif,omitempty"`      // Urdu repeating end phrase
    QafiaStems  []string `json:"qafiaStems,omitempty"` // Urdu rhyme stems before radif
    IsMatla     bool     `json:"isMatla,omitempty"`    // Urdu opening couplet rhyming indicator
    Redif       string   `json:"redif,omitempty"`      // Turkish repeating end suffix/word
    UyakStems   []string `json:"uyakStems,omitempty"`  // Turkish rhyme stems before redif
    Meter       Meter    `json:"meter"`
}

func Analyze(lang, content string) Result
```

### Ordered Implementation Steps

1. **Promote `golang.org/x/text` dependency (`apps/api/go.mod`, `apps/api/go.sum`):**
   - Import `golang.org/x/text/unicode/norm` in `internal/textnorm` and run `go mod tidy` (zero new external modules added).
2. **Implement `internal/textnorm`:**
   - `apps/api/internal/textnorm/normalize.go`: `NormalizeNFC`, `CollapseWhitespace`, `LowerTurkish`, `FoldTurkishASCII`, `NormalizeSearch` (write-time index with Turkish ASCII companion tokens), `NormalizeQuery` (query-time single-token-per-word folding compatible with `plainto_tsquery`), `NormalizeTag`, `NormalizeForProsody` (preserves Urdu `ی/ے` distinction).
   - `apps/api/internal/textnorm/detect.go`: `DetectLanguage` using Unicode script block counts + Urdu-exclusive letters/stopwords (`ur` vs `ar`) and Turkish diacritics/stopwords (`tr` vs `en`).
   - `apps/api/internal/textnorm/textnorm_test.go`: Table-driven tests across all 5 languages (NFC, `İ/ı`, harakat/tatweel, Alef/Yeh/Kaf/Heh, Bengali ZWJ/nukta, tags, query-vs-index matching, language detection edge cases) + `go/parser` import-guard test.
3. **Implement `internal/prosody` core + 4 M1 analyzers:**
   - `apps/api/internal/prosody/prosody.go`: `Result`, `Meter`, `Analyze(lang, content)`, stanza/line segmentation, canonical `RhymeScheme` assignment (`AABB`, `ABAB CDCD`, `AA BA CA`, `free`), graceful `ar` `pending_m2` fallback.
   - `apps/api/internal/prosody/en.go`: English vowel-cluster syllable counter + normalized phonetic suffix rhyme grouping + `FormHint`.
   - `apps/api/internal/prosody/ur.go`: Urdu *radif* multi-word suffix detection, *qafia* stem extraction (preserving `ی/ے`), Ghazal *matla* identification, syllable count estimate.
   - `apps/api/internal/prosody/tr.go`: Exact Turkish vowel-count *hece* meter (`7/8/11/14`) + word-boundary *durak* caesura hint + Turkish `İ/ı`-aware *redif*/*uyak* end-rhyme split.
   - `apps/api/internal/prosody/bn.go`: Bengali syllable/*matra* counter (independent vowels, kar signs, inherent vowels, hasanta clusters) + phonetic rhyme grouping (`ি/ী`, `ু/ূ`, `ন/ণ`, `শ/ষ/স` folding) + `payar`/`tripadi`/`aksharbritta`/`free` classification.
4. **Author evaluation corpus & tests (`internal/prosody/`):**
   - `apps/api/internal/prosody/testdata/corpus_en.json` (16 labeled poems)
   - `apps/api/internal/prosody/testdata/corpus_ur.json` (16 labeled poems)
   - `apps/api/internal/prosody/testdata/corpus_tr.json` (16 labeled poems)
   - `apps/api/internal/prosody/testdata/corpus_bn.json` (16 labeled poems)
   - `apps/api/internal/prosody/prosody_test.go`: Edge cases (empty, single line, 15,000-char poem `< 5ms` latency assertion, `ar` fallback, JSON round-trip) + `go/parser` import-guard test + benchmarks.
   - `apps/api/internal/prosody/eval_test.go`: Precision, Recall, F1, and feature-accuracy harness over all 64 labeled poems enforcing per-lang F1 `>= 0.80`, macro F1 `>= 0.85`, and feature accuracy `>= 0.80`.
5. **Update project docs:**
   - `specs/codebase-map.md`: Add `internal/textnorm/`, `internal/prosody/` to the Go API row.
   - `specs/api-contract.md`: Document the optional `prosodyResult` fields (`formHint`, `isMatla`, `redif`, `uyakStems`, `meter.pattern`, `meter.caesura`) alongside the existing Urdu JSON example.

---

## 3. Verification Checklist

- **Targeted iteration commands (in `apps/api`):**
  - `go test -race -v ./internal/textnorm/... ./internal/prosody/...`
  - `go test -bench=. -benchmem ./internal/textnorm/... ./internal/prosody/...`
- **Final full gate (repo root):**
  - `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`)
- **Runtime / MCP smoke check:** Not warranted (pure Go library slice with zero HTTP routes, DB changes, or Web UI).
- **Manual checks:** None required — eligible for `/spec-build --closeout`.
