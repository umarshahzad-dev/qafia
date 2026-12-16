-- Pre-M1-5a hardening and social pagination additive indexes (F-08, supporting F-07).

CREATE INDEX idx_collection_poems_poem
    ON collection_poems (poem_id);

CREATE INDEX idx_comment_likes_comment
    ON comment_likes (comment_id);

CREATE INDEX idx_poems_author_updated
    ON poems (author_id, updated_at DESC, id DESC);

CREATE INDEX idx_follows_follower_recent
    ON follows (follower_id, created_at DESC, following_id DESC);

CREATE INDEX idx_blocks_blocker_recent
    ON blocks (blocker_id, created_at DESC, blocked_id DESC);

CREATE INDEX idx_media_assets_deleted_cleanup
    ON media_assets (created_at)
    WHERE status = 'deleted';
