# Qafia — Product Vision & MVP Specification

> Single source of truth for product scope, domain rules, user capabilities, and acceptance criteria. Zero TBDs.

## 1. Product Identity & Goal

- **Name:** Qafia (*rhyme*)
- **What It Is:** A multilingual, text-first social poetry platform for writing, discovering, analyzing, and curating poetry across five scripts (`en`, `ur`, `bn`, `tr`, `ar`) with first-class RTL typography and deterministic prosody analysis.
- **Platform (MVP):** Responsive Web application (`apps/web`) backed by a versioned REST/SSE API (`apps/api`).
- **Dual Objective:** Ship a lean, usable public beta **and** demonstrate production backend engineering (multilingual text normalization, benchmarked ranked feeds, deterministic rhyme/meter analysis, fault-tolerant async AI workers, real security/IDOR tests).

## 2. Explicit Non-Goals (MVP)

- Not a general-purpose photo/video social network (media uploads are strictly limited to user profile avatars and covers).
- Not a live audio/video conferencing platform (Majlis is deferred).
- Not an unrestricted AI poetry mill (AI drafts never auto-publish; AI authorship/authenticity scoring is explicitly excluded).
- Not a monetization/ad-boost platform yet (payments and boosts are deferred).
- Never implement, stub, or create schema fields for anything listed in `docs/DEFERRED.md`.

## 3. Ubiquitous Domain Vocabulary

Use these exact terms across code, database, API, and UI (never mix with `post`, `reaction`, or `bookmark`):

- **Poem:** Literary work authored by a user (`DRAFT`, `PUBLISHED`, or `ARCHIVED`).
- **Collection (Chapbook):** User-owned curated list of published poems.
- **Like / Comment / CommentLike / Repost / Follow:** Authoritative social interactions.
- **Hashtag:** Normalized lowercase topic tag attached to a published poem (`#ghazal`, `#rain`).
- **Trending:** Per-language top hashtags and poems computed on a 24-hour rolling window.
- **Prosody Analysis:** Deterministic, synchronous rhyme (*qafia/radif/uyak*) and meter/syllable analysis computed locally in code.
- **AI Analysis / AI Draft:** Asynchronous Gemini-powered literary critique or editable poetry draft.
- **Block / Report:** User safety controls; **Admin Action** handles report review and enforcement.

## 4. Language System & Discovery Rules

### 4.1 Supported Launch Languages (5)

| Code | Language | Script | Direction | Prosody Engine |
| --- | --- | --- | --- | --- |
| `en` | English | Latin | LTR | M1 (end-rhyme scheme + syllables) |
| `ur` | Urdu | Perso-Arabic (Nastaliq) | RTL | M1 (*radif* + *qafia* detector) |
| `tr` | Turkish | Latin (extended `İ/ı`) | LTR | M1 (*hece* meter + *uyak/redif*) |
| `bn` | Bengali | Bengali | LTR | M1 (end-rhyme + syllable/matra pattern) |
| `ar` | Arabic | Arabic (Naskh) | RTL | M2 (*qafiya* detector) |

Language metadata is stored in an extensible config/table so future languages (e.g., `fa`) can be added without schema redesign.

### 4.2 Three Independent User Language Preferences

1. **`interfaceLanguage`:** Stored in DB (default `en`). MVP renders English UI chrome; full UI i18n is deferred.
2. **`primaryLanguage`:** User's top reading/writing language; receives highest ranking weight in `For You` feed and recommendations. Must always exist in `selectedLanguages`.
3. **`selectedLanguages`:** Non-empty array of 1–5 supported codes chosen during onboarding and editable in Settings.

### 4.3 Discovery-Only Language Model (No Hard Profile Walls)

- **Public Access:** Public profiles (`/u/:username`) and published poems (`/p/:id`) are readable by anyone, including logged-out guests and direct links.
- **Communities Are Derived Views:** Language views (`/explore/:lang`) filter by `poem.language`; there is no separate `community_memberships` table.
- **Personalization Scope:** `selectedLanguages` and `primaryLanguage` control default `For You` feed weighting, default search filters, Explore views, and per-language Trending.
- **Auto-Detection & Publishing:** The editor runs a deterministic Unicode-script detector to suggest a poem's primary `language` (author always confirms or overrides). Authors may attach up to 2 optional `secondaryLanguages` for display metadata only. Publishing in a supported language not yet in `selectedLanguages` succeeds and auto-adds that language to `selectedLanguages` with a UI notice.

## 5. Core Domain Rules & Content Limits

### 5.1 Accounts, Verification & Legal Minimums

- Registration requires `age >= 13` confirmation and Terms/Privacy consent.
- Password policy: **8–128 chars**, Argon2id hashed; no arbitrary symbol rules.
- **Email verification gate:** Unverified accounts may log in, edit profile, and create/edit private `DRAFT` poems. They **cannot** publish poems, like, comment, follow, repost, report, or invoke AI endpoints until verified.
- **Google OAuth linking:** Auto-links to an existing email/password account **only** when both Google (`email_verified: true`) and the Qafia account (`email_verified: true`) are verified; otherwise rejects with `409 EMAIL_EXISTS_UNVERIFIED`.
- **Hybrid account deletion:** Requires current password (or Google re-auth within 5 minutes). Hard-deletes the user record, PII, sessions, tokens, S3 avatars/covers, collections, likes, follows, reposts, notifications, and **all poems authored by the user**. Comments written by the user on *other* users' poems are hard-deleted if leaf nodes, or anonymized (`author_id = NULL`, displayed as `"Deleted Poet"`) if they have replies. Anonymized moderation audit logs are retained.

### 5.2 Poems, Formatting & Editing

- States: `DRAFT`, `PUBLISHED`, `ARCHIVED` (unpublishing moves `PUBLISHED -> DRAFT` or `ARCHIVED`; `DELETE` hard-deletes).
- Exact preservation of line breaks, blank lines (stanza spacing), punctuation, Unicode NFC normalization, and script direction.
- Editing a `PUBLISHED` poem immediately re-runs deterministic Prosody Analysis synchronously and flags any stored Gemini `AIAnalysis` as `is_stale = true` (never auto-invokes Gemini on edit).
- **Shareable Poem Cards:** Client-side export of any published poem or excerpt into a downloadable styled PNG card with proper script font, RTL support, author attribution, and Qafia URL.

### 5.3 Social, Feeds & Search

- **Feeds:**
  - `For You`: Deterministic ranked feed weighted by `primaryLanguage`, `selectedLanguages`, followed authors, engagement (`likes`, `comments`, `reposts`), and recency decay; excludes blocked users.
  - `Following`: Reverse-chronological feed of published poems and reposts from followed accounts; excludes blocked users.
  - `Explore / Language View`: Language-filtered popular/recent poems + 24h cached per-language Trending hashtags (refreshed every 15 minutes).
- **Comments:** Nested up to **depth 2** (top-level comment -> reply; replying to a reply attaches to the top-level parent with `@username` reference).
- **Blocks:** Bidirectional invisibility across profiles, poems, feeds, search, comments, reposts, and notifications; blocking automatically severs mutual follow relationships.
- **Notifications:** Triggered on 7 events (`poem_liked`, `comment_created`, `comment_replied`, `comment_liked`, `poem_reposted`, `user_followed`, `ai_job_completed`), with per-type user preferences and 90-day retention cleanup.
- **Search:** Language-aware search across poems (`title`, `content`, `hashtags`) and users (`username`, `display_name`) with Unicode NFC, Turkish `İ/ı`, Arabic/Urdu character unification, and diacritic folding.

### 5.4 AI Assistance Rules

- Both AI Literary Analysis (`10/day/user`) and AI Poetry Draft Generation (`5/day/user`) execute asynchronously (`202 Accepted`) via background queue.
- AI outputs are strictly schema-validated advisory data; provider outages never degrade or corrupt core poem reads/writes.
- Generated drafts return to the editor only and are **never** auto-published.
- No AI-authenticity/detection score is computed or displayed.

### 5.5 Hard Content & Pagination Limits

| Entity / Control | Exact Limit |
| --- | --- |
| Username | 3–30 chars (`^[a-z0-9_]+$`, lowercase unique) |
| Display Name | 1–60 chars |
| Bio | 0–300 chars |
| Poem Title | 1–120 chars |
| Poem Content | 10–15,000 chars |
| Hashtags per Poem | 0–5 tags (1–30 chars each, normalized lowercase) |
| Secondary Languages per Poem | 0–2 supported codes (excluding primary) |
| Comment Content | 1–1,000 chars (max depth 2) |
| Collections per User | Max 50 |
| Avatar / Cover Upload | Max 2 MB / Max 5 MB (JPEG, PNG, WebP verified by magic bytes) |
| Cursor Pagination | Default 20, hard max 50 |

## 6. Measurable Success & CV Benchmark Targets

| Target | Verification Threshold |
| --- | --- |
| Ranked `For You` Feed Latency | `p95 < 100ms` at >=100,000 seeded multilingual poems (`k6` + `EXPLAIN ANALYZE`) |
| Multilingual Search Latency | `p95 < 150ms` across 5 normalized scripts at >=100,000 poems |
| Search Normalization Quality | Measurable precision/recall improvement on a >=50-query multilingual eval set |
| Deterministic Prosody Engine | Reported precision/recall/F1 on >=60 hand-labeled poems (`en`, `ur`, `tr`, `bn`) |
| Concurrency & Security Integrity | 0 duplicate likes/follows/reposts under parallel load; 100% IDOR/RBAC tests green in CI |
| Beta Product Targets (Post-Launch) | >=50 weekly active poets in first wedge community; >=30% D7 retention |