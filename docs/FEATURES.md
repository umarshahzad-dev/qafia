# Qafia — Feature Overview

## How to explain Qafia in 2 sentences

Qafia is a multilingual social platform built specifically for reading, writing, and sharing poetry in **English, Urdu, Turkish, Bengali, and Arabic**, with first-class right-to-left typography and native script fonts. Unlike generic social networks, it pairs a calm literary reading experience with instant, deterministic prosody analysis (rhyme, meter, radif, qafia, hece, matra, and rawi), diacritic-aware multilingual search, shareable poem image cards, real-time notifications, optional AI literary analysis, and accountable moderation.

---

## 1. Accounts & Authentication

- **Email & Password Registration:** Poets sign up with an email address, unique handle (`@username`), display name, password (minimum 8 characters), reading/writing language preferences (1–5 languages plus a primary language), age confirmation (13+), and Terms/Privacy acceptance.
- **Email Verification:** New accounts receive a verification link by email. Unverified users can browse, read, and save private drafts, while a persistent banner reminds them to verify (with a one-click resend button) before publishing poems, interacting socially, or running AI tasks.
- **Session Persistence & Recovery:** Signed-in sessions survive page reloads automatically. Users can change their password from Settings, reset a forgotten password via a 30-minute email link (which signs out all active sessions across devices), or permanently delete their account with password or Google re-verification.
- **Optional Google Sign-In:** When a Google OAuth client ID is configured, users can sign in or register with Google and complete handle/language onboarding in one step.

---

## 2. Writing & RTL Editor

- **Multilingual Composition:** Write poems up to 15,000 characters with titles up to 120 characters, a primary language (`en`, `ur`, `tr`, `bn`, `ar`), up to 2 secondary languages, and up to 5 hashtags.
- **Native RTL & Script Typography:** Selecting Urdu or Arabic automatically switches the editor to right-to-left (`RTL`) alignment with dedicated self-hosted literary fonts for each script, while still allowing a manual `LTR` / `RTL` direction toggle at any time.
- **Automatic Script Detection:** As you type, Qafia detects the script of your draft and offers a non-blocking one-click suggestion chip (e.g., *"Switch to Urdu"*) if the text differs from the currently selected language.
- **Drafts, Lifecycle & Local Backup:** Save unpublished drafts, browse your **Drafts**, **Published**, and **Archived** poems from the editor's **My Drafts & Poems** drawer, and publish, unpublish, archive, edit, or permanently delete poems. Unsaved edits are automatically backed up in the browser session with a restore prompt and tab-close warning if you leave mid-draft.

---

## 3. Instant Prosody Analysis (`en`, `ur`, `tr`, `bn`, `ar`)

Qafia includes a built-in, deterministic prosody engine that analyzes poems live while you write (and displays the saved breakdown on every poem page) with zero external API calls:

- **English (`en`) — Syllable & Rhyme:** Line and stanza counts, rhyme scheme, form hints, and expandable per-line syllable counts.
- **Urdu (`ur`) — Radif & Qafia:** Detects **Radif** (repeating refrain), **Qafia** rhyme stems, **Matla** (opening rhyming couplet), rhyme scheme, and form hints.
- **Turkish (`tr`) — Hece Meter:** Detects syllabic **Hece** meter patterns, **caesura** breaks, **Redif**, **Uyak** rhyme stems, and per-line syllable counts.
- **Bengali (`bn`) — Matra Meter:** Computes **Matra** rhythmic units per line, meter patterns, rhyme scheme, and stanza structure.
- **Arabic (`ar`) — Qafiya & Rawi:** Identifies the **Rawi** (primary rhyme consonant), **Qafia** stems, rhyme scheme, and verse structure.

---

## 4. Poem Reader & Share Card PNG Export

- **Clean Literary Reader:** Every poem has a dedicated reader page displaying the author's avatar and follow button, language badges, properly aligned stanzas (`dir="rtl"` for Urdu/Arabic, `dir="ltr"` for English/Turkish/Bengali) with native script fonts, hashtags, prosody breakdown, optional AI analysis, and threaded responses.
- **High-Resolution Share Cards:** Readers and authors can export any published poem (or an excerpt of up to 12 lines) directly as a crisp PNG image from the **Share Poem Card** dialog:
  - **2 sizes:** Portrait 4:5 (`1080 × 1350`) and Landscape (`1200 × 630`).
  - **2 themes:** **Parchment** (light) and **Charcoal Ink** (dark).
  - Renders client-side after loading the matching script font, complete with title, selected lines, and poet attribution.

---

## 5. Profiles, Settings & Collections (Chapbooks)

- **Public Poet Profiles:** Each poet has a public page showing their cover image, avatar, display name, `@username`, bio, location, join date, literary influences (up to 10), language badges (with primary language highlighted), follower/following counts (with clickable lists), and tabs for **Poems** and **Collections**.
- **Media Uploads:** Upload JPEG, PNG, or WebP avatars (up to 2 MB) and cover banners (up to 5 MB) directly to object storage with server-side file-signature verification.
- **Collections (Chapbooks):** Curate up to 50 public or private chapbooks, add your own published poems from a picker or add any published poem by ID, remove poems, edit collection metadata/visibility, or delete chapbooks.
- **Synced Preferences:** Switch between **Light**, **Dark**, and **System** reading themes (synced across sessions), update language preferences, change your `@username`, toggle per-event notification preferences, and manage blocked accounts.

---

## 6. Social Interactions & Safety Controls

- **Engagement:** Verified accounts can **Like** and **Repost** published poems with instant optimistic UI updates and accurate, race-free counts.
- **Depth-2 Threaded Comments:** Post responses up to 1,000 characters on published poems, reply to comments (flattened cleanly to two levels with `@username` reply attribution), like comments, edit your own comments, or delete comments (comment authors and poem authors can delete). Deleted accounts' comments are preserved cleanly as *"Deleted Poet"*.
- **Follow Graph:** Follow or unfollow poets from profiles, poem pages, writer cards, and search results, and inspect any poet's Followers and Following lists.
- **Reporting:** Report any poem, comment, or user account with categorized reasons (Spam, Harassment, Hate speech, Copyright infringement, Impersonation, Other) and optional context.
- **Bidirectional Blocking:** Blocking a poet immediately removes mutual follows and hides their profile, poems, chapbooks, and comments from you — and hides yours from them — across feeds, search, and direct links. Blocked accounts can be reviewed and unblocked anytime under **Settings → Blocked Users**.

---

## 7. Discovery & Multilingual Search

- **Home Feeds:**
  - **For You:** Ranked discovery feed of published poems with one-click language filter chips (`All`, `English`, `اردو`, `Türkçe`, `বাংলা`, `العربية`).
  - **Following:** Chronological stream of published poems and reposts from poets you follow.
- **Explore Communities:** Browse all languages or dedicated language hubs (`en`, `ur`, `tr`, `bn`, `ar`), sort by **Popular** or **Recent**, click **24h Trending Hashtags** to filter poems, and discover **Suggested Poets**.
- **Contextual Sidebar:** Desktop views include a quick search box, 24h trending hashtags, and suggested poets tailored to the active language.
- **Debounced Multilingual Search:** Search across **All**, **Poems**, or **Users**, optionally filtered by language. Search normalizes scripts automatically so queries work cleanly across Turkish `İ`/`ı` casing, Arabic/Urdu diacritics and letter variants, Bengali Nukta characters, and hashtags.

---

## 8. Real-Time SSE Notifications

- **Instant Unread Badge:** Signed-in users maintain a live Server-Sent Events stream that updates the navigation unread badge immediately — without reloading the page — whenever someone likes, comments, replies, reposts, follows, or when an AI job finishes.
- **Notifications Inbox & Preferences:** View relative timestamps and deep links to the relevant poem, comment thread, profile, or editor; mark individual items or all items as read; and toggle each of the 7 notification types on or off in Settings.

---

## 9. AI Features (Google Gemini)

Qafia wires two asynchronous AI workflows backed by a background worker queue and live SSE completion updates:

- **AI Literary Analysis (on poem pages):** Produces a structured reading covering **Form**, **Style**, **Rhyme scheme**, **Meter**, **Stanza pattern**, **Themes**, and **Literary insights**. Results are cached per poem so repeat views are instant and free; if a poet edits the poem later, the panel flags the analysis as outdated and offers a **Re-analyze** button.
- **AI Draft Generator (in the editor):** Opens a slide-over **AI Draft** studio drawer where verified poets enter a topic prompt (3–300 characters), choose a language, length (`Short`, `Medium`, `Long`), and optional style/mood, preview the generated poem, and insert it into the editor (with an overwrite confirmation if unsaved text is already present).
- **Daily Quotas & Fairness:** Verified users get **10** uncached AI poem analyses and **5** AI draft generations per UTC day, with one active AI job per user at a time.
- **Behavior With vs. Without `GEMINI_API_KEY`:**
  - **With `GEMINI_API_KEY` set:** The background worker calls Google Gemini (`gemini-2.5-flash` by default, 30-second timeout, automatic retries on transient errors), saves the validated result, pushes completion over SSE, and sends an in-app notification.
  - **Without `GEMINI_API_KEY` set:** The rest of Qafia (including live 5-language prosody analysis, search, feeds, share cards, and moderation) runs normally offline. If a user triggers **Analyze with AI** or **Generate draft**, the worker immediately marks the job failed with a safe message (*"AI provider is not configured."*) and surfaces it cleanly in the UI without retrying or crashing.

---

## 10. Admin Moderation & Audit Logs

- **Role-Gated Moderation Console:** Admin accounts are promoted out-of-band via CLI (never through public sign-up). Non-admin users visiting the moderation console receive a `403 Access Denied` screen, and all admin API routes enforce server-side role checks.
- **Report Triage:** Filter reports by **Open**, **Resolved**, or **Dismissed**, inspect target previews (poem excerpts with native script/direction, comments, or user accounts), and take direct actions: **Hide/Unhide Poem**, **Hide/Unhide Comment**, **Suspend/Unsuspend User** (which immediately revokes active sessions and closes live SSE streams), **Resolve**, or **Dismiss**.
- **Required Reasons & Immutable Audit Log:** Every moderation action requires a written reason (1–500 characters) and writes an append-only entry to the **Audit Log**, which admins can filter by action type and target type.

---

## Notable Technical Strengths

- **Multi-Script Search Accuracy:** Across a 60-query multilingual evaluation covering English, Urdu, Turkish, Bengali, and Arabic, Qafia's script normalization lifts macro Precision, Recall, F1, and Mean Reciprocal Rank from **0.367** (unnormalized baseline) to **1.000** (+0.633 lift).
- **Deterministic Offline Prosody Engine:** Evaluated against an 84-poem labeled corpus across all 5 languages, achieving **0.961 macro F1** (English `0.985`, Urdu `0.987`, Turkish `0.919`, Bengali `0.913`, Arabic `1.000`) with zero external dependencies and sub-5ms execution.
- **100,000-Poem Scale Performance:** Load-tested with `k6` against 100,000 poems and 5,000 users at 20 concurrent virtual users with **0.00% errors**:
  - **For You feed:** `15.00ms` median, **`33.60ms` p95** (SLA `< 100ms`), `71.39ms` p99.
  - **Multilingual Search:** `27.68ms` median, **`88.54ms` p95** (SLA `< 150ms`), `148.74ms` p99.
  - Hot database queries run in single-digit milliseconds (`3.50ms` For You page 1, `5.69ms` Bengali search, `7.61ms` Arabic diacritic search).
- **Security & Reliability Highlights:**
  - Short-lived access tokens stay in browser memory only (never `localStorage` or `sessionStorage`); rotating 7-day refresh tokens live in `HttpOnly` cookies with automatic token-reuse detection.
  - Strict CSRF header checks, origin allowlisting, Argon2id password hashing, server-side image magic-byte inspection, non-root containers, and verified PostgreSQL backup/restore parity drills.
