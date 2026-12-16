# M1-6b — Web Discovery UI (Feeds, Explore, Trending, Writers & Search)

> Roadmap Slice: **M1-6b** (`apps/web`). Responsive editorial Web UI for Home feeds (`For You` / `Following`), Explore & Language Views (`/explore`, `/explore/:lang`), Search (`/search`), and the live right context rail (Quick Search, Language Switcher, 24h Trending Hashtags, Suggested Writers).

## Assumptions

- **Depends on M1-6a API & generated client:** Consumes the 6 typed endpoints (`feeds-for-you`, `feeds-following`, `discovery-explore`, `discovery-trending`, `discovery-writers`, `discovery-search`) and DTO aliases (`FeedActor`, `FollowingFeedItem`, `Trending`, `TrendingHashtag`, `WriterSummary`, `SearchResult`, `Poem`, `Pagination`) from **M1-6a** via `@qafia/api-client`:
  - `FollowingFeedItem`: `{ type: "poem" | "repost", activityAt, repostedBy?: { id, username, displayName, avatarUrl }, poem }`
  - `Trending`: `{ language, windowHours, computedAt, hashtags: TrendingHashtag[], poems: Poem[] }` where `TrendingHashtag` is `{ normalizedTag, displayTag, poemCount, engagementScore }`
  - `WriterSummary`: `{ id, username, displayName, avatarUrl, bio, primaryLanguage, selectedLanguages, poemsCount, followersCount, isFollowing }`
  - `GET /api/v1/search`: `{ data: { poems: Poem[], users: WriterSummary[], hasMoreUsers: boolean }, pagination: Pagination }`.
- **M1-5b social controls compatibility:** When M1-5b's interactive Like / Repost / Follow controls exist in `apps/web/src/features/social/` (or shared components), `PoemCard` and `WriterCard` compose them directly for optimistic toggles; if any social control is absent at build time, counts render read-only with navigation links to `/p/:poemId` and `/u/:username` without stubbing backend writes.
- **Guest `Following` tab visibility:** Per `specs/ui-ux.md` §4, guests on `/` see `For You` plus a concise editorial top sign-in banner (with `Sign in` and `Join` links); the `Following` tab is shown only to authenticated users.
- **Right context rail language sync:** The right rail's active discovery language defaults to `:lang` when on `/explore/:lang`, otherwise `?language=` on `/search`, otherwise the authenticated user's `primaryLanguage`, otherwise `"en"`. Clicking a language pill in the right rail navigates to `/explore/:lang`.
- **Mobile discovery access:** Because the right context rail is hidden below `1024px`, the sticky mobile top bar gains a Search link (`>= 44x44px` touch target) to `/search`, the mobile bottom nav unlocks `Explore` (`/explore`), and `/explore` renders Trending Hashtags + Suggested Writers inline so mobile readers have full discovery parity.
- **Strict Ink & Parchment tokens:** Zero raw hex color literals or default Tailwind palette classes—all styling uses semantic tokens from `apps/web/src/index.css`.

## Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **App Shell Navigation & Mobile Search Trigger** | Desktop left rail (`AppShell`) replaces the disabled `Explore (Soon)` slot with `<NavLink to="/explore">`. Mobile bottom nav replaces `Explore (Soon)` with `<NavLink to="/explore">` (`>= 44x44px`). Mobile sticky top bar includes a `Search` link to `/search` (`>= 44x44px`, accessible label). `Notifications` and `Admin` remain `Soon` placeholders until M1-7c/M2. |
| **R2** | **Home Feed (`/`) — `For You` & `Following`** | Replaces the M0-3b placeholder language list on `/` with `HomePage`. Authenticated users get accessible `For You` and `Following` tabs (`role="tablist"`/`role="tab"`). Guests see `For You` + concise editorial top sign-in banner (`Sign in` / `Join`). `For You` supports optional language filter pills (`All` + 5 languages) and cursor pagination (`Load more`) via `useInfiniteQuery` -> `GET /api/v1/feeds/for-you`. `Following` paginates `GET /api/v1/feeds/following` and renders `"Reposted by @${item.repostedBy.username}"` attribution headers when `item.type === "repost" && item.repostedBy`. Both tabs implement all 4 UI states (Loading skeletons, Populated, Empty with concrete CTA, Error with `extractApiErrorMessage` + Retry). |
| **R3** | **Reusable `PoemCard` & `WriterCard`** | `PoemCard` displays author (`UserAvatar`, display name, `@username` link, date), language badge, title, line-break-preserving poem excerpt (`lang`, `dir`, `poemFontClass`, `whitespace-pre-wrap`, `break-words`, `bidi-plaintext`, max 6 lines + `"Read full poem"` link to `/p/:poemId`), clickable `#hashtag` chips linking to `/explore/:lang?hashtag=:tag`, engagement counts (or M1-5b interactive buttons), and `Share Card` button opening `ShareCardModal`. `WriterCard` displays avatar, display name, `@username`, language badge, bio snippet, poems/followers count, profile link, and optional Follow control. |
| **R4** | **Explore & Language Community View (`/explore`, `/explore/:lang`)** | Both routes render `ExplorePage`. Includes language tab strip (`All` + `en`, `ur`, `tr`, `bn`, `ar` with native names & `dir`), `Popular` / `Recent` sort toggle synced to `?sort=`, active `?hashtag=` chip with clear button, 24h Trending Hashtags strip (for active language; clicking sets `?hashtag=`), Suggested Writers section (`GET /api/v1/discover/writers`), and cursor-paginated poems (`GET /api/v1/explore`). Invalid `:lang` param renders a safe error/recovery view with links to valid languages. Implements all 4 explicit UI states (including language-specific empty CTA, e.g., `"No poems in Urdu yet — write the first one"` -> `/write`). |
| **R5** | **Debounced Search Page (`/search`)** | Syncs `?q=`, `?type=all\|poems\|users`, and `?language=` with URL search params. Input debounces at **350ms** before issuing `GET /api/v1/search`; pressing Enter submits immediately. Renders `All`, `Poems`, `Users` tabs and language filter pills. `All` tab displays matching poets preview (`<= 5` + `"See all poets"` button when `hasMoreUsers`) and cursor-paginated poems; `Poems` and `Users` tabs paginate their respective lists. Implements Idle (blank `q`), Loading, Populated, Empty, and Error + Retry states. |
| **R6** | **Live Right Context Rail (`>= 1024px`)** | Replaces disabled `Quick search (Soon)` and `Trending & Writers (Soon)` cards in `AppShell` with live components: (1) Quick Search form navigating to `/search?q=...` on submit; (2) interactive Language Switcher pills navigating to `/explore/:lang` with active highlight; (3) 24h Trending Hashtags card (`GET /api/v1/trending?language=<activeLang>`) with Loading/Populated/Empty/Error+Retry states; (4) Suggested Writers card (`GET /api/v1/discover/writers?language=<activeLang>&limit=5`) with Loading/Populated/Empty/Error+Retry states. |
| **R7** | **RTL, Typography & Accessibility Floor** | Every poem title/excerpt and native language label sets explicit `lang` + `dir` (`rtl` for `ur`/`ar`, `ltr` for `en`/`tr`/`bn`), `bidi-plaintext`, and per-script font classes (`lang-ur`, `lang-ar`, `lang-bn`, `lang-ltr`). Semantic `<article>`, `<nav>`, `<main>`, visible keyboard focus rings, zero raw hex/default Tailwind palette classes, `prefers-reduced-motion` respected. |

## Non-Goals

- No backend API changes (completed in **M1-6a**).
- No SSE notifications, unread bell badge, or AI panels (**M1-7c**).
- No Admin moderation UI (**M2**).
- No infinite-scroll intersection-observer auto-fetching traps (explicit accessible `"Load more"` button for predictable pagination and keyboard navigation).

## Ordered Implementation Plan

1. **Shared Discovery Components (`apps/web/src/features/feed/`):**
   - `PoemCard.tsx`: Reusable editorial poem card (`PoemDTO` + optional `repostedBy` header + `ShareCardModal` integration + RTL/script typography + clickable hashtag chips).
   - `WriterCard.tsx`: Reusable compact/full poet card (`WriterSummary` + avatar + language badge + counts + profile link / optional M1-5b follow button).
   - `DiscoveryContextRail.tsx`: Live desktop right rail widgets (Quick Search form, Language Switcher links, 24h Trending Hashtags query card, Suggested Writers query card with all 4 UI states).
2. **Feed & Explore Pages (`apps/web/src/features/feed/` & `apps/web/src/features/home/`):**
   - `HomePage.tsx` (in `apps/web/src/features/home/HomePage.tsx`, composing `features/feed/`): `For You` & `Following` tabs, guest sign-in banner, language pills, `useInfiniteQuery` feeds, 4 UI states.
   - `ExplorePage.tsx` (in `apps/web/src/features/feed/ExplorePage.tsx`): `/explore` and `/explore/:lang` view with language strip, `popular`/`recent` toggle, `?hashtag=` filter + 24h Trending pills, Suggested Writers section, cursor-paginated poems, invalid `:lang` guard, 4 UI states.
3. **Search Page (`apps/web/src/features/search/`):**
   - `SearchPage.tsx`: `/search` page with 350ms debounced search input + Enter immediate submit, URL query param sync (`q`, `type`, `language`), `All`/`Poems`/`Users` tabs, language pills, cursor pagination, Idle + 4 UI states.
4. **Routing & Shell Wiring:**
   - `apps/web/src/App.tsx`: Register `/explore`, `/explore/:lang`, and `/search` routes inside `<AppShell />`.
   - `apps/web/src/app/shell.tsx`: Unlock desktop & mobile `Explore` links, add mobile top-bar `Search` trigger, mount `<DiscoveryContextRail />` in the right sticky rail.
   - Update `specs/codebase-map.md` only if top-level entries change (no change needed since `src/features/` is already listed).
5. **Unit & Component Tests (`apps/web/src/`):**
   - Update `apps/web/src/App.test.tsx` for the new Home feed, unlocked `Explore` nav, mobile `Search` trigger, and live right rail.
   - Add `apps/web/src/features/feed/discovery.test.tsx` covering:
     - Home `For You` (guest banner + language filter + pagination + 4 states) and `Following` (authenticated tab + repost attribution + empty state).
     - `/explore` & `/explore/ur` (RTL `dir="rtl"` + `lang-ur`, `popular`/`recent` toggle, `?hashtag=` filter & clear, invalid `:lang` handling, 4 states).
     - Right rail Quick Search submit navigation, Trending Hashtags 4 states, Suggested Writers 4 states.
   - Add `apps/web/src/features/search/search.test.tsx` covering:
     - 350ms debounce behavior (fake timers), immediate Enter submit, URL param sync, `All` / `Poems` / `Users` switching, language filter, pagination, Idle/Loading/Empty/Error+Retry states.

## Verification Checklist

- **Targeted iteration:** `pnpm --filter web test` and `pnpm --filter web typecheck` and `pnpm --filter web biome check`.
- **Final gate:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`) passes completely.
- **Runtime / MCP smoke check:** **Warranted** — boot Docker Compose (`make up`) and verify live via `chrome-devtools-mcp` across desktop (`1280px`) and mobile (`390px`) viewports:
  - `/` renders `For You` feed + guest banner (and `Following` tab when signed in), plus right rail Quick Search, Trending, and Suggested Writers.
  - `/explore` and `/explore/ur` render RTL Urdu typography (`dir="rtl"`), hashtag filtering, and `Popular`/`Recent` switching with zero console errors.
  - `/search` debounces queries, switches `All`/`Poems`/`Users` tabs, and filters by language.
- **Manual checks:** Verify dark & light theme contrast on cards, hashtag chips, and RTL Urdu/Arabic excerpts during the MCP visual check.
