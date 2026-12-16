-- name: CreatePoem :one
INSERT INTO poems (
    id,
    author_id,
    title,
    content,
    language,
    secondary_languages,
    status,
    prosody_result,
    search_text,
    published_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10
)
RETURNING *;

-- name: GetPoemByIDForUpdate :one
SELECT *
FROM poems
WHERE id = $1
FOR UPDATE;

-- name: GetPoemDetailByID :one
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.secondary_languages,
    p.status,
    p.is_hidden,
    p.prosody_result,
    p.likes_count,
    p.comments_count,
    p.reposts_count,
    p.published_at,
    p.created_at,
    p.updated_at,
    u.username AS author_username,
    u.display_name AS author_display_name,
    u.primary_language AS author_primary_language,
    u.status AS author_status,
    COALESCE(av.storage_key, '')::text AS author_avatar_storage_key,
    ai.job_id AS ai_job_id,
    ai.result AS ai_result,
    COALESCE(ai.is_stale, FALSE)::boolean AS ai_is_stale,
    ai.analyzed_at AS ai_analyzed_at,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM follows f
            WHERE f.follower_id = sqlc.narg(viewer_id)::uuid
              AND f.following_id = u.id
        )
    )::boolean AS is_following,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
               OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
        )
    )::boolean AS is_blocked,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM poem_likes pl
            WHERE pl.user_id = sqlc.narg(viewer_id)::uuid
              AND pl.poem_id = p.id
        )
    )::boolean AS is_liked,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM reposts rp
            WHERE rp.user_id = sqlc.narg(viewer_id)::uuid
              AND rp.poem_id = p.id
        )
    )::boolean AS is_reposted
FROM poems p
JOIN users u ON u.id = p.author_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
LEFT JOIN poem_ai_analyses ai ON ai.poem_id = p.id
WHERE p.id = sqlc.arg(id);

-- name: IsBlockedBetween :one
SELECT EXISTS (
    SELECT 1 FROM blocks b
    WHERE (b.blocker_id = $1 AND b.blocked_id = $2)
       OR (b.blocker_id = $2 AND b.blocked_id = $1)
)::boolean AS is_blocked;

-- name: UpdatePoemFields :one
UPDATE poems
SET title               = $2,
    content             = $3,
    language            = $4,
    secondary_languages = $5,
    prosody_result      = $6,
    search_text         = $7,
    updated_at          = NOW()
WHERE id = $1
RETURNING *;

-- name: PublishPoemRow :one
UPDATE poems
SET status         = 'published',
    published_at   = COALESCE(published_at, $2),
    prosody_result = $3,
    search_text    = $4,
    updated_at     = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdatePoemStatus :one
UPDATE poems
SET status     = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkPoemAIAnalysisStale :exec
UPDATE poem_ai_analyses
SET is_stale   = TRUE,
    updated_at = NOW()
WHERE poem_id = $1
  AND is_stale = FALSE;

-- name: IncrementUserPoemsCount :exec
UPDATE users
SET poems_count = poems_count + 1,
    updated_at  = NOW()
WHERE id = $1;

-- name: DecrementUserPoemsCount :exec
UPDATE users
SET poems_count = GREATEST(poems_count - 1, 0),
    updated_at  = NOW()
WHERE id = $1;

-- name: AppendUserSelectedLanguage :one
UPDATE users
SET selected_languages = array_append(selected_languages, sqlc.arg(language)::text),
    updated_at         = NOW()
WHERE id = sqlc.arg(user_id)
  AND NOT (sqlc.arg(language)::text = ANY(selected_languages))
  AND cardinality(selected_languages) < 5
RETURNING id;

-- name: DeleteCollectionPoemsByPoemID :many
DELETE FROM collection_poems
WHERE poem_id = $1
RETURNING collection_id;

-- name: DecrementCollectionsPoemsCountByIDs :exec
WITH locked AS (
    SELECT id
    FROM collections
    WHERE id = ANY(sqlc.arg(ids)::uuid[])
    ORDER BY id
    FOR UPDATE
)
UPDATE collections c
SET poems_count = GREATEST(c.poems_count - 1, 0),
    updated_at  = NOW()
FROM locked
WHERE c.id = locked.id;

-- name: DeletePoemByID :exec
DELETE FROM poems
WHERE id = $1;

-- name: UpsertHashtag :one
INSERT INTO hashtags (id, normalized_tag, display_tag)
VALUES ($1, $2, $3)
ON CONFLICT (normalized_tag) DO NOTHING
RETURNING id, normalized_tag, display_tag;

-- name: GetHashtagByNormalizedTag :one
SELECT id, normalized_tag, display_tag
FROM hashtags
WHERE normalized_tag = $1;

-- name: DeletePoemHashtags :exec
DELETE FROM poem_hashtags
WHERE poem_id = $1;

-- name: InsertPoemHashtag :exec
INSERT INTO poem_hashtags (poem_id, hashtag_id)
VALUES ($1, $2)
ON CONFLICT (poem_id, hashtag_id) DO NOTHING;

-- name: ListHashtagsByPoemID :many
SELECT h.id, h.normalized_tag, h.display_tag
FROM poem_hashtags ph
JOIN hashtags h ON h.id = ph.hashtag_id
WHERE ph.poem_id = $1
ORDER BY h.normalized_tag ASC;

-- name: ListHashtagsByPoemIDs :many
SELECT ph.poem_id, h.normalized_tag, h.display_tag
FROM poem_hashtags ph
JOIN hashtags h ON h.id = ph.hashtag_id
WHERE ph.poem_id = ANY(sqlc.arg(poem_ids)::uuid[])
ORDER BY ph.poem_id ASC, h.normalized_tag ASC;

-- name: ListMyPoemsByUpdated :many
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.secondary_languages,
    p.status,
    p.is_hidden,
    p.prosody_result,
    p.likes_count,
    p.comments_count,
    p.reposts_count,
    p.published_at,
    p.created_at,
    p.updated_at,
    u.username AS author_username,
    u.display_name AS author_display_name,
    u.primary_language AS author_primary_language,
    COALESCE(av.storage_key, '')::text AS author_avatar_storage_key,
    EXISTS (
        SELECT 1 FROM poem_likes pl
        WHERE pl.user_id = sqlc.arg(author_id)
          AND pl.poem_id = p.id
    )::boolean AS is_liked,
    EXISTS (
        SELECT 1 FROM reposts rp
        WHERE rp.user_id = sqlc.arg(author_id)
          AND rp.poem_id = p.id
    )::boolean AS is_reposted
FROM poems p
JOIN users u ON u.id = p.author_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE p.author_id = sqlc.arg(author_id)
  AND (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (p.updated_at, p.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY p.updated_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListMyPublishedPoems :many
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.secondary_languages,
    p.status,
    p.is_hidden,
    p.prosody_result,
    p.likes_count,
    p.comments_count,
    p.reposts_count,
    p.published_at,
    p.created_at,
    p.updated_at,
    u.username AS author_username,
    u.display_name AS author_display_name,
    u.primary_language AS author_primary_language,
    COALESCE(av.storage_key, '')::text AS author_avatar_storage_key,
    EXISTS (
        SELECT 1 FROM poem_likes pl
        WHERE pl.user_id = sqlc.arg(author_id)
          AND pl.poem_id = p.id
    )::boolean AS is_liked,
    EXISTS (
        SELECT 1 FROM reposts rp
        WHERE rp.user_id = sqlc.arg(author_id)
          AND rp.poem_id = p.id
    )::boolean AS is_reposted
FROM poems p
JOIN users u ON u.id = p.author_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE p.author_id = sqlc.arg(author_id)
  AND p.status = 'published'
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (p.published_at, p.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY p.published_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListPublishedPoemsByAuthor :many
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.secondary_languages,
    p.status,
    p.is_hidden,
    p.prosody_result,
    p.likes_count,
    p.comments_count,
    p.reposts_count,
    p.published_at,
    p.created_at,
    p.updated_at,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM poem_likes pl
            WHERE pl.user_id = sqlc.narg(viewer_id)::uuid
              AND pl.poem_id = p.id
        )
    )::boolean AS is_liked,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM reposts rp
            WHERE rp.user_id = sqlc.narg(viewer_id)::uuid
              AND rp.poem_id = p.id
        )
    )::boolean AS is_reposted
FROM poems p
WHERE p.author_id = sqlc.arg(author_id)
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND (sqlc.narg(language)::text IS NULL OR p.language = sqlc.narg(language)::text)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (p.published_at, p.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY p.published_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit);
