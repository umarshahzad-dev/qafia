-- Qafia Baseline Schema (PostgreSQL 16)
-- Forward-only migration matching specs/data-model.md Sections 2-6.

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

CREATE INDEX idx_poems_author_status
    ON poems (author_id, status, published_at DESC, id DESC);

-- Multilingual search indexes
CREATE INDEX idx_poems_search_vector
    ON poems USING GIN (search_vector)
    WHERE status = 'published' AND is_hidden = FALSE;

CREATE INDEX idx_poems_search_text_trgm
    ON poems USING GIN (search_text gin_trgm_ops)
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
