# Qafia — Editorial UI/UX & Multilingual Typography Specification

> Responsive Web SPA (`apps/web`: React 19, Vite, TypeScript, Tailwind CSS v4, React Router v7). Editorial "Ink & Parchment" sanctuary aesthetic—deliberate typography, zero generic AI-purple gradients, full RTL/bidi support. Zero TBDs.

## 1. Visual Direction & Design Tokens

- **Aesthetic:** Editorial "Ink & Parchment" literary sanctuary—generous reading whitespace, crisp hairline borders, restrained ink accents, zero neon glow or purple SaaS gradients.
- **Themes:** `light`, `dark`, and `system` (default `system`), persisted via `user.theme` and synced on `data-theme` at `<html>`.

| Token | Light Mode (Parchment) | Dark Mode (Charcoal Ink) | Usage |
| --- | --- | --- | --- |
| `--bg-canvas` | `#FAF7F0` | `#121110` | Main page background |
| `--bg-surface` | `#FFFFFF` | `#1B1917` | Poem cards, panels, modals |
| `--bg-subtle` | `#F1ECE1` | `#25221F` | Inputs, code/prosody pills, hover states |
| `--text-primary` | `#1C1917` | `#F2EDE4` | Headings, poem body text (WCAG AAA contrast) |
| `--text-muted` | `#57534E` | `#A8A29E` | Metadata, timestamps, secondary labels (WCAG AA) |
| `--border-hairline` | `#E4DDD0` | `#2E2A26` | Card dividers, structural rules |
| `--accent-primary` | `#8C2D38` | `#D49A5A` | Primary CTA, active tab, links (Burgundy Ink / Warm Amber) |
| `--accent-danger` | `#B91C1C` | `#EF4444` | Destructive actions, validation errors |
| `--accent-success` | `#1E6B4B` | `#52B788` | Verified states, confirmations, positive feedback |
| `--accent-warning` | `#9A5B13` | `#E5A93B` | Unverified-email banner, stale AI badge, non-destructive cautions |

### Brand Identity

- **Wordmark & Tagline:** Wordmark `Qafia` set in `Playfair Display` (`font-display`), paired with the tagline *"Multilingual poetry sanctuary"*.
- **Ink & Parchment Discipline:** Generous reading whitespace, crisp `1px` hairline dividers (`--border-hairline`), quiet parchment (`#FAF7F0` / `#FFFFFF`) or charcoal (`#121110` / `#1B1917`) surfaces, restrained burgundy/amber accents, and zero neon glow or purple SaaS gradients.
- **Strict Semantic Tokens:** All components in `apps/web` must use semantic theme tokens from `apps/web/src/index.css` (`@theme inline`)—never raw hex literals or default Tailwind palette classes.

## 2. Per-Script Typography & RTL/Bidi Rules

Every poem body, title, editor input, comment, and shareable card **must** set explicit `lang="<iso>"` and `dir="rtl" | "ltr"` attributes derived from the poem's `language`. Self-host all webfonts via `@fontsource` (or serve with `crossOrigin="anonymous"` and `font-display: swap`) so client-side Canvas card exports never fail with CORS taint errors.

| Language | Code | Direction | Web Font Stack | Line-Height Rule |
| --- | --- | --- | --- | --- |
| English / Turkish | `en`, `tr` | `ltr` | Titles: `Playfair Display`; UI: `Manrope`; Poem body: `Newsreader` / `Georgia`, serif | `1.75` (`28px` at `16px` body) |
| Urdu | `ur` | `rtl` | `Noto Nastaliq Urdu`, serif | `2.35` (mandatory extra vertical rhythm so Nastaliq ascenders/descenders never clip) |
| Arabic | `ar` | `rtl` | `Amiri`, serif | `2.0` |
| Bengali | `bn` | `ltr` | `Noto Serif Bengali`, serif | `1.9` |

### Strict Poetry Rendering Rules

- Preserve exact line breaks and blank lines using `white-space: pre-wrap` and `overflow-wrap: break-word` (never collapse whitespace or strip blank stanza lines).
- Mixed-script comments and poems apply `unicode-bidi: plaintext` on user-generated text blocks so embedded LTR/RTL phrases never scramble punctuation.
- Ghazal/couplet layout: render stanza breaks with `1.25rem` spacing; keep poem reading column capped at `65ch` for comfortable scanning.
- UI chrome (navbar, buttons, settings) stays LTR English in MVP while poem containers switch direction independently.

## 3. Layout Shell & Navigation

- **Desktop (`>= 1024px`):** Clean 3-column reading shell:
  - Left sticky rail (`220px`): Wordmark, `Home` (`For You` / `Following`), `Explore`, `Write`, `Notifications` (live unread badge via SSE), `Profile`, `Settings`, plus `Admin` link visible only when `user.role === 'admin'`.
  - Center reading column (`max-w-[680px]`): Primary feed, poem reader, or editor.
  - Right context rail (`300px`): Quick search box, language switcher pills (`en`, `ur`, `tr`, `bn`, `ar`), 24h Trending hashtags for active language, Suggested Writers card (`GET /discover/writers`), and compact `/terms` + `/privacy` footer links.
- **Mobile Web (`< 1024px`):** Single-column reading flow with sticky top bar (Logo, Search trigger, Notifications bell) and fixed bottom navigation bar (`Home`, `Explore`, `Write`, `Profile`).

## 4. Screen Map & URL Routes

| Route | Auth | Purpose |
| --- | --- | --- |
| `/` | Public / OptionalAuth | Home feed (`For You` & `Following` tabs; guests see `For You` + concise top sign-in banner) |
| `/explore` and `/explore/:lang` | Public / OptionalAuth | Language community view, hashtag filter, 24h Trending hashtags, Suggested Writers, popular/recent poems |
| `/search` | Public / OptionalAuth | Debounced (`350ms`) search across `All`, `Poems`, `Users` with language filter |
| `/p/:poemId` | Public / OptionalAuth | Full poem reader, Prosody breakdown panel, AI Analysis panel, Comments (depth 2), Shareable Card export modal |
| `/write` and `/write/:poemId` | Auth | Distraction-free poem editor with auto script-detection chip, RTL toggle, secondary language tags, live Prosody preview, Draft save, AI Draft drawer |
| `/u/:username` | Public / OptionalAuth | Poet profile: cover, avatar, bio, influences, language badges, Follow/Block/Report, tabs (`Poems`, `Collections`) — likes remain private |
| `/collections/:collectionId` | Public / OptionalAuth | Curated chapbook view with poem list & owner management controls |
| `/notifications` | Auth | Live SSE-updated activity stream + mark-read controls |
| `/settings` | Auth | Tabs: `Profile & Media`, `Languages`, `Account & Security` (password, verification, delete), `Notifications`, `Blocked Users`, `Appearance` |
| `/login`, `/register`, `/forgot-password`, `/reset-password`, `/verify-email` | Public | Auth flows (onboarding collects `username`, `primaryLanguage`, `selectedLanguages`, `ageConfirmed`, `termsAccepted`) |
| `/terms`, `/privacy` | Public | Real legal Terms of Service and Privacy Policy pages (including copyright notice and Gemini data disclosure) |
| `/admin/reports` | Admin (M2) | Open/resolved report queue, hide content, suspend user, immutable audit log table |

## 5. Shareable Poem Image Card Spec

- Accessible via **Share Card** button on any published poem (`/p/:poemId` or poem card menu).
- Rendered 100% client-side via HTML5 Canvas (`1080x1350` portrait 4:5 for Instagram/WhatsApp or `1200x630` landscape for X).
- Controls: choose excerpt (up to 12 lines or full short poem), switch theme (`Parchment` / `Charcoal Ink`), await `document.fonts.ready` with self-hosted `@fontsource` fonts and RTL alignment, poet `@username`, and subtle `qafia` URL footer.

## 6. Standard States & Accessibility Floor

- **Every data-driven screen must implement 4 explicit states:**
  1. **Loading:** Structural skeleton matching card/poem dimensions (no blank flash).
  2. **Populated:** Real data with optimistic updates only where cleanly reversible (`like`, `follow`, `repost`).
  3. **Empty:** Clear 1-line explanation + concrete next action (e.g., `"No poems in Urdu yet — write the first one"`).
  4. **Error:** Human-readable message from `error.message` + Retry button (never raw stack traces or JSON).
- **Draft Protection:** Unsaved poem editor content auto-backs up to `sessionStorage` per draft ID and warns on browser navigation before unload.
- **Unverified Email Banner:** Non-intrusive sticky bar for unverified users with one-click `"Resend verification email"` button.
- **Accessibility:** Semantic landmarks (`<main>`, `<nav>`, `<article>`), visible `2px` focus rings on keyboard navigation, `>= 44x44px` touch targets on mobile, `>= 4.5:1` text contrast, state never communicated by color alone, `prefers-reduced-motion` respected.