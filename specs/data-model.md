# Qafia — Database Schema, Indexes & Core Query Specification

> PostgreSQL 16 physical data model (`pgx/v5` + `sqlc` + `golang-migrate`). Single source of truth for tables, constraints, indexes, counters, deletion semantics, and benchmarked queries. Zero TBDs.

## 1. Conventions & Core Rules

- **Primary Keys:** Application-generated **UUIDv7** (`uuid.NewV7()` in Go) stored as `UUID PRIMARY KEY` for time-ordered B-tree locality and deterministic cursor tie-breaking.
- **Timestamps:** Always `TIMESTAMPTZ` (UTC).
- **No Base64 Media:** `users` references `media_assets(id)` (S3/MinIO keys); raw binaries never enter PostgreSQL.
- **No Separate Community Membership Table:** Language communities are derived views over `poems.language` and `users.selected_languages`.
- **Counter Integrity:** Denormalized counters (`likes_count`, `comments_count`, `reposts_count`, `followers_count`, `following_count`, `poems_count`, `replies_count`) are updated **atomically in the same SQL transaction** as the underlying mutation and never accepted from client payloads.
- **Migrations:** Forward-only SQL files in `apps/api/db/migrations/` (`000001_init.up.sql`, etc.). Production schema changes must be backward-compatible; indexes on large tables use `CREATE INDEX CONCURRENTLY`.

## 2. Extensions & Lookup Tables

```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Extensible supported-languages catalog (adding fa or others requires 1 INSERT, zero schema changes)
CREATE TABLE languages (
    code        TEXT PRIMARY KEY,              -- ISO 639-1: en, ur, bn, tr, ar
    name        TEXT NOT NULL,
    native_name TEXT NOT NULL,
    direction   TEXT NOT NULL CHECK (direction IN ('ltr', 'rtl')),
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order  SMALLINT NOT NULL DEFAULT 0
);

INSERT INTO languages (code, name, native_name, direction, sort_order) VALUES
    ('en', 'English', 'English', 'ltr', 1),
    ('ur', 'Urdu',    'اردو',     'rtl', 2),
    ('tr', 'Turkish', 'Türkçe',  'ltr', 3),
    ('bn', 'Bengali', 'বাংলা',    'ltr', 4),
    ('ar', 'Arabic',  'العربية',  'rtl', 5);
```

## 3. Identity, Auth & Media Tables

```sql
CREATE TABLE users (
    id                 UUID PRIMARY KEY,
    email              TEXT NOT NULL,
    username           TEXT NOT NULL,
    display_name       TEXT NOT NULL,
    password_hash      TEXT,                   -- Argon2id; NULL only for Google-only accounts
    google_sub         TEXT UNIQUE,
    role               TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    status             TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    email_verified     BOOLEAN NOT NULL DEFAULT FALSE,
    age_confirmed_at   TIMESTAMPTZ NOT NULL,
    terms_accepted_at  TIMESTAMPTZ NOT NULL,
    bio                TEXT NOT NULL DEFAULT '' CHECK (char_length(bio) <= 300),
    location           TEXT NOT NULL DEFAULT '' CHECK (char_length(location) <= 100),
    influences         TEXT[] NOT NULL DEFAULT '{}',
    avatar_media_id    UUID,                   -- FK added after media_assets creation
    cover_media_id     UUID,                   -- FK added after media_assets creation
    theme              TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('light', 'dark', 'system')),
    interface_language TEXT NOT NULL DEFAULT 'en' REFERENCES languages(code),
    primary_language   TEXT NOT NULL DEFAULT 'en' REFERENCES languages(code),
    selected_languages TEXT[] NOT NULL DEFAULT ARRAY['en'],
    followers_count    INTEGER NOT NULL DEFAULT 0 CHECK (followers_count >= 0),
    following_count    INTEGER NOT NULL DEFAULT 0 CHECK (following_count >= 0),
    poems_count        INTEGER NOT NULL DEFAULT 0 CHECK (poems_count >= 0),
    token_version      INTEGER NOT NULL DEFAULT 1,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT users_email_lowercase         CHECK (email = lower(email)),
    CONSTRAINT users_username_format         CHECK (username ~ '^[a-z0-9_]{3,30}$'),
    CONSTRAINT users_display_name_len        CHECK (char_length(display_name) BETWEEN 1 AND 60),
    CONSTRAINT users_selected_langs_nonempty CHECK (cardinality(selected_languages) BETWEEN 1 AND 5),
    CONSTRAINT users_primary_in_selected     CHECK (primary_language = ANY(selected_languages))
);

CREATE UNIQUE INDEX idx_users_email_unique    ON users (email);
CREATE UNIQUE INDEX idx_users_username_unique ON users (username);
CREATE INDEX idx_users_username_trgm          ON users USING GIN (username gin_trgm_ops);
CREATE INDEX idx_users_display_name_trgm      ON users USING GIN (lower(display_name) gin_trgm_ops);
CREATE INDEX idx_users_selected_langs_gin     ON users USING GIN (selected_languages) WHERE status = 'active';
CREATE INDEX idx_users_active_id              ON users (id) WHERE status = 'active';
CREATE INDEX idx_users_suspended_id           ON users (id) WHERE status <> 'active';

CREATE TABLE media_assets (
    id           UUID PRIMARY KEY,
    owner_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose      TEXT NOT NULL CHECK (purpose IN ('avatar', 'cover')),
    storage_key  TEXT NOT NULL UNIQUE,
    mime_type    TEXT NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/webp')),
    size_bytes   INTEGER NOT NULL CHECK (
        (purpose = 'avatar' AND size_bytes BETWEEN 1 AND 2097152) OR
        (purpose = 'cover'  AND size_bytes BETWEEN 1 AND 5242880)
    ),
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'deleted')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    confirmed_at TIMESTAMPTZ
);

CREATE INDEX idx_media_assets_pending_cleanup ON media_assets (created_at) WHERE status = 'pending';
CREATE INDEX idx_media_assets_owner           ON media_assets (owner_id, purpose);

ALTER TABLE users
    ADD CONSTRAINT fk_users_avatar_media FOREIGN KEY (avatar_media_id) REFERENCES media_assets(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_users_cover_media  FOREIGN KEY (cover_media_id)  REFERENCES media_assets(id) ON DELETE SET NULL;

-- Rotating refresh tokens with family-based reuse detection
CREATE TABLE refresh_tokens (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id  UUID NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,           -- SHA-256 hex of opaque random token
    used_at    TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address INET,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_refresh_tokens_user   ON refresh_tokens (user_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_refresh_tokens_family ON refresh_tokens (family_id);
CREATE INDEX idx_refresh_tokens_expiry ON refresh_tokens (expires_at);

-- Single-use tokens for email verification and password reset
CREATE TABLE auth_tokens (
    id          UUID PRIMARY KEY,
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose     TEXT NOT NULL CHECK (purpose IN ('email_verify', 'password_reset')),
    token_hash  TEXT NOT NULL UNIQUE,          -- SHA-256 hex
    expires_at  TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_auth_tokens_user_purpose ON auth_tokens (user_id, purpose) WHERE consumed_at IS NULL;
```

## 4. Poetry, Hashtags & Collections Tables

```sql
CREATE TABLE poems (
    id                  UUID PRIMARY KEY,
    author_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title               TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 120),
    content             TEXT NOT NULL CHECK (char_length(content) BETWEEN 10 AND 15000),
    language            TEXT NOT NULL REFERENCES languages(code),
    secondary_languages TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(secondary_languages) <= 2),
    status              TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived')),
    is_hidden           BOOLEAN NOT NULL DEFAULT FALSE,  -- Admin moderation takedown flag
    prosody_result      JSONB,                           -- Synchronous deterministic output (en, ur, tr, bn; ar M2)
    search_text         TEXT NOT NULL DEFAULT '',        -- Normalized via internal/textnorm (title + content + tags)
    search_vector       TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', search_text)) STORED,
    likes_count         INTEGER NOT NULL DEFAULT 0 CHECK (likes_count >= 0),
    comments_count      INTEGER NOT NULL DEFAULT 0 CHECK (comments_count >= 0),
    reposts_count       INTEGER NOT NULL DEFAULT 0 CHECK (reposts_count >= 0),
    published_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT poems_published_at_required     CHECK (status <> 'published' OR published_at IS NOT NULL),
    CONSTRAINT poems_primary_not_in_secondary  CHECK (NOT (language = ANY(secondary_languages)))
);

-- Core feed & profile indexes (partial indexes exclude drafts/archived/hidden poems)
CREATE INDEX idx_poems_published_lang_recent
    ON poems (language, published_at DESC, id DESC)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_published_recent
    ON poems (published_at DESC, id DESC)
    WHERE status = 'published' AND is_hidden = FALSE;

-- Covering partial indexes for 100k+ For You Index-Only Scans (migration 000003)
CREATE INDEX idx_poems_for_you_hot_cover
    ON poems (published_at DESC, id DESC)
    INCLUDE (author_id, language, likes_count, comments_count, reposts_count)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_for_you_lang_cover
    ON poems (language, published_at DESC, id DESC)
    INCLUDE (author_id, likes_count, comments_count, reposts_count)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_for_you_eng20_cover
    ON poems (published_at DESC, id DESC)
    INCLUDE (author_id, language, likes_count, comments_count, reposts_count)
    WHERE status = 'published' AND is_hidden = FALSE
      AND (1 + 2 * likes_count + 3 * comments_count + 4 * reposts_count) >= 20;

CREATE INDEX idx_poems_for_you_eng80_cover
    ON poems (published_at DESC, id DESC)
    INCLUDE (author_id, language, likes_count, comments_count, reposts_count)
    WHERE status = 'published' AND is_hidden = FALSE
      AND (1 + 2 * likes_count + 3 * comments_count + 4 * reposts_count) >= 80;

CREATE INDEX idx_poems_author_status
    ON poems (author_id, status, published_at DESC, id DESC);

-- Multilingual search indexes
CREATE INDEX idx_poems_search_vector
    ON poems USING GIN (search_vector)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_search_text_trgm
    ON poems USING GIN (search_text gin_trgm_ops)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_title_trgm
    ON poems USING GIN (lower(title) gin_trgm_ops)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE TABLE hashtags (
    id             UUID PRIMARY KEY,
    normalized_tag TEXT NOT NULL UNIQUE CHECK (char_length(normalized_tag) BETWEEN 1 AND 30),
    display_tag    TEXT NOT NULL CHECK (char_length(display_tag) BETWEEN 1 AND 30),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE poem_hashtags (
    poem_id    UUID NOT NULL REFERENCES poems(id) ON DELETE CASCADE,
    hashtag_id UUID NOT NULL REFERENCES hashtags(id) ON DELETE CASCADE,
    PRIMARY KEY (poem_id, hashtag_id)
);

CREATE INDEX idx_poem_hashtags_hashtag ON poem_hashtags (hashtag_id, poem_id);

CREATE TABLE collections (
    id          UUID PRIMARY KEY,
    owner_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 300),
    is_public   BOOLEAN NOT NULL DEFAULT TRUE,
    poems_count INTEGER NOT NULL DEFAULT 0 CHECK (poems_count >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_collections_owner ON collections (owner_id, created_at DESC);

CREATE TABLE collection_poems (
    collection_id UUID NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    poem_id       UUID NOT NULL REFERENCES poems(id) ON DELETE CASCADE,
    added_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (collection_id, poem_id)
);

CREATE INDEX idx_collection_poems_added ON collection_poems (collection_id, added_at DESC);
```

## 5. Social Graph, Engagement & Safety Tables

```sql
CREATE TABLE follows (
    follower_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    following_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (follower_id, following_id),
    CHECK (follower_id <> following_id)
);

CREATE INDEX idx_follows_following ON follows (following_id, created_at DESC);

CREATE TABLE blocks (
    blocker_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    blocked_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (blocker_id, blocked_id),
    CHECK (blocker_id <> blocked_id)
);

CREATE INDEX idx_blocks_blocked ON blocks (blocked_id, blocker_id);

CREATE TABLE poem_likes (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    poem_id    UUID NOT NULL REFERENCES poems(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, poem_id)
);

CREATE INDEX idx_poem_likes_poem ON poem_likes (poem_id, created_at DESC);

CREATE TABLE reposts (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    poem_id    UUID NOT NULL REFERENCES poems(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, poem_id)
);

CREATE INDEX idx_reposts_user_recent ON reposts (user_id, created_at DESC, id DESC);
CREATE INDEX idx_reposts_poem        ON reposts (poem_id);

-- Max nesting depth = 2 (top-level comment: parent_id IS NULL; reply: parent_id references a top-level comment)
CREATE TABLE comments (
    id                UUID PRIMARY KEY,
    poem_id           UUID NOT NULL REFERENCES poems(id) ON DELETE CASCADE,
    author_id         UUID REFERENCES users(id) ON DELETE SET NULL,  -- Nullable for Hybrid Deletion ("Deleted Poet")
    parent_id         UUID REFERENCES comments(id) ON DELETE CASCADE,
    reply_to_user_id  UUID REFERENCES users(id) ON DELETE SET NULL,
    content           TEXT NOT NULL CHECK (char_length(content) BETWEEN 1 AND 1000),
    is_deleted_author BOOLEAN NOT NULL DEFAULT FALSE,
    is_hidden         BOOLEAN NOT NULL DEFAULT FALSE,
    likes_count       INTEGER NOT NULL DEFAULT 0 CHECK (likes_count >= 0),
    replies_count     INTEGER NOT NULL DEFAULT 0 CHECK (replies_count >= 0),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_comments_poem_top
    ON comments (poem_id, created_at ASC, id ASC)
    WHERE parent_id IS NULL AND is_hidden = FALSE;

CREATE INDEX idx_comments_parent_replies
    ON comments (parent_id, created_at ASC, id ASC)
    WHERE parent_id IS NOT NULL AND is_hidden = FALSE;

CREATE INDEX idx_comments_author ON comments (author_id) WHERE author_id IS NOT NULL;

CREATE TABLE comment_likes (
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    comment_id UUID NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, comment_id)
);
```

## 6. Notifications, Async AI & Moderation Tables

```sql
CREATE TABLE notifications (
    id           UUID PRIMARY KEY,
    recipient_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    actor_id     UUID REFERENCES users(id) ON DELETE SET NULL,
    type         TEXT NOT NULL CHECK (type IN (
        'poem_liked', 'comment_created', 'comment_replied',
        'comment_liked', 'poem_reposted', 'user_followed', 'ai_job_completed'
    )),
    target_type  TEXT NOT NULL CHECK (target_type IN ('poem', 'comment', 'user', 'ai_job')),
    target_id    UUID NOT NULL,
    metadata     JSONB NOT NULL DEFAULT '{}'::jsonb,
    read_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notifications_recipient_feed
    ON notifications (recipient_id, created_at DESC, id DESC);

CREATE INDEX idx_notifications_recipient_unread
    ON notifications (recipient_id)
    WHERE read_at IS NULL;

CREATE INDEX idx_notifications_retention
    ON notifications (created_at);

CREATE TABLE notification_preferences (
    user_id          UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    poem_liked       BOOLEAN NOT NULL DEFAULT TRUE,
    comment_created  BOOLEAN NOT NULL DEFAULT TRUE,
    comment_replied  BOOLEAN NOT NULL DEFAULT TRUE,
    comment_liked    BOOLEAN NOT NULL DEFAULT TRUE,
    poem_reposted    BOOLEAN NOT NULL DEFAULT TRUE,
    user_followed    BOOLEAN NOT NULL DEFAULT TRUE,
    ai_job_completed BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ai_jobs (
    id                UUID PRIMARY KEY,
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    poem_id           UUID REFERENCES poems(id) ON DELETE CASCADE,
    job_type          TEXT NOT NULL CHECK (job_type IN ('analysis', 'generate')),
    status            TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'processing', 'completed', 'failed')),
    request_payload   JSONB NOT NULL,
    result_payload    JSONB,
    error_code        TEXT,
    error_message     TEXT,
    provider          TEXT NOT NULL DEFAULT 'gemini',
    model             TEXT NOT NULL,
    prompt_tokens     INTEGER NOT NULL DEFAULT 0,
    completion_tokens INTEGER NOT NULL DEFAULT 0,
    attempts          SMALLINT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at      TIMESTAMPTZ
);

CREATE INDEX idx_ai_jobs_user_recent ON ai_jobs (user_id, created_at DESC);
CREATE INDEX idx_ai_jobs_active_lock ON ai_jobs (user_id) WHERE status IN ('queued', 'processing');

-- Latest validated Gemini literary analysis for a poem (NO authenticity/AI-detector field)
CREATE TABLE poem_ai_analyses (
    poem_id     UUID PRIMARY KEY REFERENCES poems(id) ON DELETE CASCADE,
    job_id      UUID NOT NULL REFERENCES ai_jobs(id) ON DELETE CASCADE,
    result      JSONB NOT NULL,   -- { form, style, themes[], rhymeScheme, meter, stanzaPattern, insights }
    is_stale    BOOLEAN NOT NULL DEFAULT FALSE,
    analyzed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE reports (
    id              UUID PRIMARY KEY,
    reporter_id     UUID REFERENCES users(id) ON DELETE SET NULL,
    target_type     TEXT NOT NULL CHECK (target_type IN ('poem', 'comment', 'user')),
    target_id       UUID NOT NULL,
    reason          TEXT NOT NULL CHECK (reason IN (
        'spam', 'harassment', 'hate_speech', 'copyright', 'impersonation', 'other'
    )),
    details         TEXT NOT NULL DEFAULT '' CHECK (char_length(details) <= 500),
    status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'dismissed')),
    resolved_by     UUID REFERENCES users(id) ON DELETE SET NULL,
    resolution_note TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at     TIMESTAMPTZ
);

CREATE INDEX idx_reports_open_queue ON reports (status, created_at ASC) WHERE status = 'open';
CREATE INDEX idx_reports_target     ON reports (target_type, target_id);

-- Retained permanently even after user deletion (admin_id/target references anonymized when user is purged)
CREATE TABLE admin_audit_logs (
    id          UUID PRIMARY KEY,
    admin_id    UUID REFERENCES users(id) ON DELETE SET NULL,
    action      TEXT NOT NULL CHECK (action IN (
        'hide_poem', 'unhide_poem', 'hide_comment', 'unhide_comment',
        'suspend_user', 'unsuspend_user', 'resolve_report', 'dismiss_report'
    )),
    target_type TEXT NOT NULL CHECK (target_type IN ('poem', 'comment', 'user', 'report')),
    target_id   UUID NOT NULL,
    report_id   UUID REFERENCES reports(id) ON DELETE SET NULL,
    reason      TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 500),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_admin_audit_logs_recent ON admin_audit_logs (created_at DESC);
```

## 7. Transactional Consistency & Hybrid Deletion Rules

### 7.1 Atomic Counter Rules

- **Social Toggles (Like / Follow / Repost / Collection Add):** Run `INSERT ... ON CONFLICT DO NOTHING RETURNING 1`. Increment the target counter **only if 1 row was inserted** inside the same SQL transaction. Reverse identically on `DELETE ... RETURNING 1`. Guarantees zero counter drift under parallel requests.
- **`users.poems_count`:** Increment by `1` strictly on transition into `status = 'published'` (`DRAFT/ARCHIVED -> PUBLISHED`, or direct publish on create). Decrement by `1` strictly on transition out of `status = 'published'` (`unpublish`, `archive`, `DELETE`, or admin `hide_poem`; increment on `unhide_poem` if `status = 'published'`).
- **Block Side-Effects:** Inside one transaction: insert into `blocks`, delete any mutual rows in `follows`, and decrement affected `followers_count` / `following_count` strictly by the deleted row counts.

### 7.2 Hybrid Account Deletion Sequence (`DELETE /api/v1/users/me`)

Executed in a single SQL transaction (after password or recent Google re-auth verification), followed by async S3 key deletion:

1. Collect all `storage_key` values from `media_assets WHERE owner_id = $userId`.
2. Decrement counters on other users/poems affected by the deleting user's outgoing `follows`, `poem_likes`, `comment_likes`, and `reposts`.
3. For comments authored by `$userId` on **other users' poems**:
   - If `parent_id IS NULL AND replies_count > 0`: update `author_id = NULL, is_deleted_author = TRUE, content = '[deleted]'`.
   - Otherwise (leaf comment or reply): `DELETE FROM comments` and decrement parent `replies_count` / poem `comments_count`.
4. `DELETE FROM users WHERE id = $userId` (cascades `refresh_tokens`, `auth_tokens`, `media_assets`, `poems` authored by user, `collections`, `follows`, `blocks`, `poem_likes`, `reposts`, `comment_likes`, `notifications`, `notification_preferences`, `ai_jobs`; sets `NULL` on `reports` and `admin_audit_logs` to preserve anonymized audit trail).
5. Commit transaction, clear refresh cookie, revoke user SSE channel, and enqueue `asynq` task to delete collected S3 keys from MinIO/R2.

## 8. Core Benchmarked Query Patterns

### 8.1 Ranked `For You` Feed (30-Day Hot Window + Older Archive Fallback)

```sql
-- Phase 1 ("hot"): Bounded 30-day window for p95 < 100ms at 100k+ poems.
-- Fast path (`ListForYouHotPoemsFast`) scans 3 exact upper-bound buckets
-- (<=10h all, 10h..28h eng>=20, 28h..30d eng>=80) with mathematical guarantee for rank_score >= 1.5,
-- falling back to full 30-day `ListForYouHotPoems` when rows <= limit or tail < 1.5.
-- Both use float8 arithmetic, covering Index-Only Scans, materialized viewer blocks, and suspended_users partial index.
-- If Phase 1 returns fewer than $limit rows, service transitions cursor phase to "archive"
-- and queries published_at < $anchor_ts - INTERVAL '30 days' ORDER BY published_at DESC, id DESC.
WITH viewer_blocks AS MATERIALIZED (
    SELECT blocked_id AS user_id FROM blocks WHERE $viewer_id IS NOT NULL AND blocker_id = $viewer_id
    UNION ALL
    SELECT blocker_id AS user_id FROM blocks WHERE $viewer_id IS NOT NULL AND blocked_id = $viewer_id
),
suspended_users AS MATERIALIZED (
    SELECT id FROM users WHERE status <> 'active'
),
candidate_poems AS (
    SELECT
        p.id,
        p.published_at,
        (
            (
                CASE
                    WHEN p.language = $primary_lang THEN 2.0::float8
                    WHEN p.language = ANY($selected_langs) THEN 1.3::float8
                    ELSE 0.4::float8
                END
                * CASE WHEN f.following_id IS NOT NULL THEN 1.5::float8 ELSE 1.0::float8 END
                * (1.0::float8 + 2.0::float8 * p.likes_count::float8 + 3.0::float8 * p.comments_count::float8 + 4.0::float8 * p.reposts_count::float8)
            ) / POWER(GREATEST(EXTRACT(EPOCH FROM ($anchor_ts - p.published_at))::float8 / 3600.0::float8, 0.0::float8) + 2.0::float8, 1.5::float8)
        )::float8 AS rank_score
    FROM poems p
    LEFT JOIN follows f
        ON $viewer_id IS NOT NULL AND f.follower_id = $viewer_id AND f.following_id = p.author_id
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND p.published_at >= $anchor_ts - INTERVAL '30 days'
      AND (p.published_at - $anchor_ts) <= INTERVAL '0 seconds'
      AND p.author_id <> ALL(ARRAY(SELECT user_id FROM viewer_blocks))
      AND p.author_id <> ALL(ARRAY(SELECT id FROM suspended_users))
)
SELECT c.id, c.rank_score, c.published_at
FROM candidate_poems c
WHERE ($cursor_score IS NULL OR (c.rank_score, c.id) < ($cursor_score, $cursor_id))
ORDER BY c.rank_score DESC, c.id DESC
LIMIT $limit + 1;
```

### 8.2 Chronological `Following` Feed (Poems + Reposts)

```sql
WITH feed_events AS (
    SELECT p.id AS poem_id, p.author_id AS actor_id, NULL::UUID AS reposted_by, p.published_at AS activity_at, p.id AS item_id
    FROM poems p
    JOIN follows f ON f.following_id = p.author_id AND f.follower_id = $viewer_id
    WHERE p.status = 'published' AND p.is_hidden = FALSE
    UNION ALL
    SELECT r.poem_id, p.author_id AS actor_id, r.user_id AS reposted_by, r.created_at AS activity_at, r.id AS item_id
    FROM reposts r
    JOIN follows f ON f.following_id = r.user_id AND f.follower_id = $viewer_id
    JOIN poems p ON p.id = r.poem_id AND p.status = 'published' AND p.is_hidden = FALSE
)
SELECT fe.*
FROM feed_events fe
WHERE NOT EXISTS (
    SELECT 1 FROM blocks b
    WHERE (b.blocker_id = $viewer_id AND b.blocked_id = fe.actor_id)
       OR (b.blocker_id = fe.actor_id AND b.blocked_id = $viewer_id)
)
  AND ($cursor_ts IS NULL OR (fe.activity_at, fe.item_id) < ($cursor_ts, $cursor_id))
ORDER BY fe.activity_at DESC, fe.item_id DESC
LIMIT $limit + 1;
```

### 8.3 Multilingual Poem Search (FTS + Trigram Fallback)

```sql
-- $norm_query is normalized via internal/textnorm before binding.
-- FTS executes first using `idx_poems_search_vector` and inline title/engagement scoring (avoiding TOAST detoasting);
-- `trgm_fallback` runs via `idx_poems_title_trgm` ONLY when FTS returns 0 matches.
WITH fts_matches AS MATERIALIZED (
    SELECT
        p.id,
        (
            1.0::float8
            + CASE WHEN to_tsvector('simple', p.title) @@ plainto_tsquery('simple', $norm_query) THEN 1.5::float8 ELSE 0.0::float8 END
            + LN(1.0::float8 + p.likes_count::float8 + 2.0::float8 * p.comments_count::float8 + 2.0::float8 * p.reposts_count::float8) * 0.2::float8
        )::float8 AS relevance
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
      AND ($lang_filter IS NULL OR p.language = $lang_filter)
      AND p.search_vector @@ plainto_tsquery('simple', $norm_query)
      AND NOT EXISTS (SELECT 1 FROM blocks b WHERE $viewer_id IS NOT NULL AND b.blocker_id = $viewer_id AND b.blocked_id = p.author_id)
      AND NOT EXISTS (SELECT 1 FROM blocks b WHERE $viewer_id IS NOT NULL AND b.blocker_id = p.author_id AND b.blocked_id = $viewer_id)
),
trgm_fallback AS (
    SELECT p.id, similarity(lower(p.title), $norm_query)::float8 AS relevance
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE NOT EXISTS (SELECT 1 FROM fts_matches)
      AND p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
      AND ($lang_filter IS NULL OR p.language = $lang_filter)
      AND lower(p.title) % $norm_query
      AND NOT EXISTS (SELECT 1 FROM blocks b WHERE $viewer_id IS NOT NULL AND b.blocker_id = $viewer_id AND b.blocked_id = p.author_id)
      AND NOT EXISTS (SELECT 1 FROM blocks b WHERE $viewer_id IS NOT NULL AND b.blocker_id = p.author_id AND b.blocked_id = $viewer_id)
),
matched_poems AS (
    SELECT id, relevance FROM fts_matches
    UNION ALL
    SELECT id, relevance FROM trgm_fallback
)
SELECT m.id, m.relevance
FROM matched_poems m
WHERE ($cursor_score IS NULL OR (m.relevance, m.id) < ($cursor_score, $cursor_id))
ORDER BY m.relevance DESC, m.id DESC
LIMIT $limit + 1;
```

### 8.4 Writer Discovery Query (`GET /api/v1/discover/writers`)

```sql
-- Recommends active & emerging poets in viewer's languages (excludes self, already followed, suspended, blocked)
SELECT u.id, u.username, u.display_name, u.bio, u.primary_language, u.selected_languages,
       u.poems_count, u.followers_count,
       (
           CASE WHEN u.primary_language = $primary_lang THEN 2.0 ELSE 1.0 END
           + LEAST(u.poems_count, 20) * 0.15
           + (CASE WHEN u.followers_count < 50 THEN 0.75 ELSE 0.0 END) -- Emerging-writer boost
       ) AS writer_score
FROM users u
WHERE u.status = 'active'
  AND u.poems_count > 0
  AND u.selected_languages && $target_langs
  AND ($viewer_id IS NULL OR u.id <> $viewer_id)
  AND ($viewer_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM follows f WHERE f.follower_id = $viewer_id AND f.following_id = u.id
  ))
  AND ($viewer_id IS NULL OR NOT EXISTS (
      SELECT 1 FROM blocks b
      WHERE (b.blocker_id = $viewer_id AND b.blocked_id = u.id)
         OR (b.blocker_id = u.id AND b.blocked_id = $viewer_id)
  ))
ORDER BY writer_score DESC, u.id DESC
LIMIT $limit + 1;
```

### 8.5 24-Hour Per-Language Trending Hashtags (Worker Batch Query — Every 15 Min)

```sql
SELECT h.normalized_tag, h.display_tag, COUNT(DISTINCT p.id) AS poem_count,
       SUM(1 + p.likes_count + p.comments_count + p.reposts_count) AS engagement_score
FROM poem_hashtags ph
JOIN hashtags h ON h.id = ph.hashtag_id
JOIN poems p    ON p.id = ph.poem_id
WHERE p.language = $lang
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND p.published_at >= NOW() - INTERVAL '24 hours'
GROUP BY h.id, h.normalized_tag, h.display_tag
ORDER BY engagement_score DESC, poem_count DESC
LIMIT 10;
```

## 9. Benchmark Seeder Specification (`cmd/seed`)

- Deterministic CLI seeder (`go run ./cmd/seed --users 5000 --poems 100000`) populates realistic multilingual poems across `en`, `ur`, `tr`, `bn`, and `ar` (including diacritics, Turkish `İ/ı`, RTL stanzas, hashtags, likes, follows, and blocks) to verify:
  - `For You` feed `p95 < 100ms` via `k6` + `EXPLAIN (ANALYZE, BUFFERS)`.
  - Multilingual search `p95 < 150ms` via `k6`.