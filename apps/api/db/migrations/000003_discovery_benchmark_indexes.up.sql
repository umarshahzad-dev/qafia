-- M2-3b discovery scale benchmark additive covering indexes (R4).
-- Backward-compatible, additive-only indexes for 100k+ poem For You Index-Only Scans.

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

CREATE INDEX idx_users_active_id
    ON users (id)
    WHERE status = 'active';

CREATE INDEX idx_users_suspended_id
    ON users (id)
    WHERE status <> 'active';

CREATE INDEX idx_poems_title_trgm
    ON poems USING GIN (lower(title) gin_trgm_ops)
    WHERE status = 'published' AND is_hidden = FALSE;
