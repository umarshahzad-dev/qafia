# Feature Spec: M2-2 — Arabic (`ar`) Prosody Module & Labeled Corpus Eval

**Branch:** `feat/m2-2-arabic-prosody`  
**Roadmap Item:** `M2-2` (`specs/roadmap.md`)

## 1. Assumptions, Requirements & Non-Goals

### Assumptions
- **Classical *qafiya* / *rawi* focus (no *'arud* scansion):** Deterministic undiacritized Arabic cannot reliably scan the 16 quantitative *buhur* without a morphological vocalizer; `meter.system` is `"qafiya_rawi"` with lightweight Arabic syllable estimation (`syllablesPerLine`).
- **Prosody-only Arabic normalization:** `textnorm.NormalizeForProsody("ar", ...)` uses a dedicated `normalizeArabicProsody` helper (leaving `NormalizeSearch`, `NormalizeQuery`, and `NormalizeTag` unchanged) so Arabic `ك` (`\u0643`) is not folded to Urdu `ک` (`\u06A9`), `ى` stays distinct from `ي`, and `ة` stays distinct from `ه` prior to *rawi* extraction.
- **Line layout:** Each non-blank newline is one prosodic line, supporting hemistich-per-line (`AA BA CA`, `AB CB DB`), full-bayt-per-line (`AAAA`), stanzaic (`AABB`, `ABAB`), and free verse (`free`) consistently with `en`/`ur`/`tr`/`bn`.
- **Final-word *rawi* extraction (no multi-word Arabic *radif* stripping):** *Rawi* is extracted from the final Arabic word of each line after stripping classical *wasl* endings, maximizing classical *qasida* precision.
- **No SQL schema change:** `poems.prosody_result` is `JSONB`; pre-existing rows with `meter.system = "pending_m2"` remain valid and render passively.

### Requirements (`R1..R6`)

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **Arabic Prosody Normalization (`internal/textnorm`)** | `NormalizeForProsody("ar", text)` preserves line breaks and blank-line stanzas, strips *harakat* (`\u064B-\u065F`, `\u0670`) and *tatweel* (`\u0640`), normalizes Alef variants (`أ إ آ ٱ` -> `ا`), normalizes Persian/Urdu `ک` -> `ك` and `ی` -> `ي` (keeping Arabic `ك` `\u0643`), preserves `ى` distinct from `ي`, and preserves `ة` distinct from `ه`. All existing `NormalizeSearch`, `NormalizeQuery`, and `NormalizeTag` tests remain green unchanged. |
| **R2** | **Pure Go Arabic *Qafiya* / *Rawi* Engine (`internal/prosody/ar.go`)** | Zero DB/network imports (`TestProsodyPackageIsolation` passes). Extracts per-line *rawi* consonant & *qafiya* key handling: (a) trailing *wasl* long vowels (`ا`, `و`, `ي`, `ى` when preceded by a consonant; `ى` phonetically grouped with `ا` for vowel-ending rhymes), (b) trailing pronominal *wasl* suffixes (`-ها`, `-هم`, `-هن`, `-هما`, `-ه` when attached to a stem of length >= 2 so radical `-ه` like `مياه`/`شفاه` retains `ه` as *rawi*), (c) feminine `-ة` (resolving *rawi* to the preceding consonant, e.g. `قريبة`/`غريبة` -> `ب`), (d) short/single-letter edge words without panicking. Emits `language: "ar"`, `lineCount`, `stanzaCount`, `rhymeScheme` (via `assignRhymeScheme`, or `"free"`), `rawi` (dominant *rawi* consonant when `rhymeScheme != "free"`), `qafiaStems` (deduped rhyming end words matching the primary rhyme key), `isMatla` (`lineCount >= 2 && keys[0] != "" && keys[0] == keys[1]`), `formHint` (`qasida`, `qita`, `rubai`, `stanzaic`, `free`), and `meter` (`system: "qafiya_rawi"`, `syllablesPerLine`). |
| **R3** | **API Pipeline Wiring & `< 5ms` Latency** | `prosody.Analyze("ar", ...)` and auto-detected Arabic (`prosody.Analyze("", ...)`) invoke `analyzeAR` across `POST /api/v1/poems/preview-prosody`, publish, and edit. Empty/whitespace Arabic input returns `lineCount: 0, stanzaCount: 0, meter.system: "qafiya_rawi"`. A ~15,000-char Arabic poem runs `Analyze("ar", ...)` + `NormalizeSearch("ar", ...)` in `< 5ms` average latency in unit tests, plus `BenchmarkAnalyzeAR`. |
| **R4** | **Labeled Arabic Corpus & CI Evaluation (`corpus_ar.json`)** | `apps/api/internal/prosody/testdata/corpus_ar.json` contains `>= 18` labeled Arabic poems covering: classical *qasida* with *tasri'* (`AA BA CA`) and without *tasri'* (`AB CB DB`), full-bayt monorhyme (`AAAA`), *qita*, *rubai* (`AABA`/`AAAA`), stanzaic/`AABB`/`ABAB`, pronominal *wasl* suffixes (`-ها`, `-ه`, `-هم`), feminine `-ة`, radical `-ه`, *alif maqsura* `-ى`, diacritized (*tashkeel*) verse, and *shi'r hurr* (`free`). `TestProsodyCorpusEvaluation` evaluates all 5 languages (`en`, `ur`, `tr`, `bn`, `ar`, total `>= 75` poems), validates `expected.rawi`, enforces per-language rhyme-pair `F1 >= 0.80`, per-language feature accuracy `>= 0.80`, and 5-language `MacroF1 >= 0.85`, and explicitly logs Arabic `Precision`, `Recall`, `F1`, `FeatureAcc`, and 5-language `MacroF1` for reuse in `M2-5` benchmarks. |
| **R5** | **OpenAPI & TypeScript Client Sync (`rawi`)** | `prosody.Result` adds `Rawi string \`json:"rawi,omitempty"\``. Running `make gen` updates `apps/api/openapi.yaml` and `packages/api-client/src/schema.d.ts` with optional `rawi?: string`. `specs/api-contract.md` and `specs/architecture.md` reflect `rawi` and `qafiya_rawi`. |
| **R6** | **Web `ProsodyPanel` Arabic Display** | `apps/web/src/features/poem/ProsodyPanel.tsx` maps `qafiya_rawi` -> `"Arabic Qafiya & Rawi"`, renders an RTL `Rawi` section/badge (using semantic tokens and `poemFontClass(lang)` / `dir="rtl"`) whenever `prosody.rawi` is non-empty, removes the `"arrives in Milestone 2"` copy from active Arabic results, and keeps `pending_m2` only as a passive legacy label (`"Arabic Prosody (Legacy)"`) for any pre-M2-2 DB rows. Updated Vitest coverage in `poem.test.tsx`. |

### Non-Goals
- Quantitative classical *'arud* scansion (16 *buhur* / *tafa'il*) or automatic diacritization.
- Multi-word trailing Arabic *radif* stripping.
- Database migrations or backfilling existing `poems.prosody_result` JSONB rows.
- Deferred items (`docs/DEFERRED.md`): Persian (`fa`), full UI chrome i18n.

---

## 2. Ordered Implementation Plan

1. **Textnorm (`apps/api/internal/textnorm/`):**
   - `normalize.go`: Add `normalizeArabicProsody(s string) string` and call it from `NormalizeForProsody` under `case LangAR`.
   - `textnorm_test.go`: Add unit tests verifying Arabic prosody normalization (`ك` preserved, `ى` vs `ي` distinct, `ة` vs `ه` distinct, *harakat*/*tatweel* stripped, Alef unified) while confirming `NormalizeSearch("ar", ...)` is unaffected.
2. **Prosody Engine (`apps/api/internal/prosody/`):**
   - `prosody.go`: Add `Rawi string \`json:"rawi,omitempty"\`` to `Result`; remove the `pending_m2` short-circuit in `Analyze`; update `systemForLang(LangAR)` to `"qafiya_rawi"`; route `case textnorm.LangAR` to `analyzeAR`. Update package doc comment.
   - `ar.go` (new): Implement `analyzeAR`, *rawi* & *qafiya* key extractor (handling *wasl* suffixes `-ها/-هم/-هن/-هما/-ه`, feminine `-ة`, trailing long vowels `ا/و/ي/ى`, radical `-ه`, primary rhyme selection), `detectFormHintAR`, and `countLineSyllablesAR`.
3. **Labeled Arabic Corpus & Tests (`apps/api/internal/prosody/`):**
   - `testdata/corpus_ar.json` (new): Curate `>= 18` labeled Arabic poems covering all required forms, *wasl*/suffix/diacritic edge cases, and free verse.
   - `eval_test.go`: Add `"ar"` to `langs`, add `Rawi string \`json:"rawi"\`` to `corpusExpected` and check `got.Rawi == entry.Expected.Rawi`, update minimum total corpus assertion from `60` to `75`, and keep explicit `t.Logf` output of per-language `Precision`, `Recall`, `F1`, `FeatureAcc` (including `[ar]`) plus 5-language `MacroF1`.
   - `prosody_test.go`: Replace `"arabic pending_m2 fallback"` test with Arabic *qafiya*/*rawi* unit tests (including diacritized *qasida*, *wasl* pronouns, feminine `-ة`, radical `-ه`, empty input, auto-detect, JSON round-trip), add a ~15k-char Arabic `< 5ms` latency test, and add `BenchmarkAnalyzeAR`.
4. **Poems API Tests (`apps/api/internal/poems/`):**
   - `poems_test.go`: Update the two `pending_m2` expectations (`preview-prosody` and publish/create tests) to assert `meter.system == "qafiya_rawi"` plus non-empty `rhymeScheme`/`rawi` on rhyming Arabic input.
5. **Codegen & Specs Sync:**
   - Run `make gen` to regenerate `apps/api/openapi.yaml` and `packages/api-client/src/schema.d.ts`.
   - Update `specs/api-contract.md` (document optional `rawi` and `qafiya_rawi` in Section 5 `prosodyResult` comment) and `specs/architecture.md` (Section 4.2 Arabic bullet: remove `— M2`).
   - `specs/codebase-map.md`: No update needed (no new top-level folders or entry modules).
6. **Web `ProsodyPanel` (`apps/web/src/features/poem/`):**
   - `ProsodyPanel.tsx`: Add `qafiya_rawi: "Arabic Qafiya & Rawi"` to `SYSTEM_LABELS`, update `pending_m2` fallback label to `"Arabic Prosody (Legacy)"`, remove the `"arrives in Milestone 2"` notice box, and render an RTL `Rawi` block/badge using semantic tokens (`border-hairline`, `bg-canvas`, `text-muted`, `text-ink`) when `prosody.rawi` is present.
   - `poem.test.tsx`: Update the Arabic `ProsodyPanel` test to verify `Arabic Qafiya & Rawi`, `Rawi` rendering, `Rhyme`, and `Qafia stems` (and optionally verify legacy `pending_m2` still renders without crashing).

---

## 3. Verification Checklist

- **Targeted Iteration Checks:**
  - `go test -v -race ./internal/textnorm ./internal/prosody` (confirm `[ar]` Precision, Recall, F1, FeatureAcc, 5-language MacroF1, `< 5ms` latency, and package isolation)
  - `go test -bench=BenchmarkAnalyzeAR -benchmem ./internal/prosody`
  - `go test -race ./internal/poems`
  - `pnpm --filter web test -- src/features/poem/poem.test.tsx`
- **Codegen Drift Check:**
  - `make gen` completes cleanly and `openapi.yaml` + `packages/api-client/src/schema.d.ts` include `rawi?: string`.
- **Final Gate Command:**
  - `GOFLAGS='-p=2' make check` (from `specs/lessons.md`: `golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`).
- **Runtime / MCP Smoke Check:**
  - **Not warranted.** Pure Go deterministic prosody engine + minor `ProsodyPanel.tsx` label/chip update fully verified by Go unit/integration tests and Vitest. Suitable for `/spec-build --closeout`.
- **Minimal Manual Checks:**
  - None required (record exact `[ar]` Precision/Recall/F1 and 5-language MacroF1 from `go test -v ./internal/prosody` in the closeout summary for `M2-5` README benchmarks).
