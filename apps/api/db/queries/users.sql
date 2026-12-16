-- name: GetPublicProfileByUsername :one
SELECT
    u.id,
    u.username,
    u.display_name,
    u.bio,
    u.location,
    u.influences,
    u.primary_language,
    u.selected_languages,
    u.followers_count,
    u.following_count,
    u.poems_count,
    u.created_at,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key,
    COALESCE(cv.storage_key, '')::text AS cover_storage_key,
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
    )::boolean AS is_blocked
FROM users u
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
LEFT JOIN media_assets cv ON cv.id = u.cover_media_id AND cv.status = 'active'
WHERE u.username = lower(sqlc.arg(username))
  AND u.status = 'active';

-- name: GetUserWithMediaByID :one
SELECT
    u.id,
    u.email,
    u.username,
    u.display_name,
    u.role,
    u.status,
    u.email_verified,
    u.bio,
    u.location,
    u.influences,
    u.avatar_media_id,
    u.cover_media_id,
    u.theme,
    u.interface_language,
    u.primary_language,
    u.selected_languages,
    u.followers_count,
    u.following_count,
    u.poems_count,
    u.created_at,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key,
    COALESCE(cv.storage_key, '')::text AS cover_storage_key
FROM users u
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
LEFT JOIN media_assets cv ON cv.id = u.cover_media_id AND cv.status = 'active'
WHERE u.id = $1;

-- name: GetUserByIDForUpdate :one
SELECT *
FROM users
WHERE id = $1
FOR UPDATE;

-- name: UpdateUserProfile :one
UPDATE users
SET display_name = COALESCE(sqlc.narg(display_name)::text, display_name),
    bio          = COALESCE(sqlc.narg(bio)::text, bio),
    location     = COALESCE(sqlc.narg(location)::text, location),
    influences   = COALESCE(sqlc.narg(influences)::text[], influences),
    theme        = COALESCE(sqlc.narg(theme)::text, theme),
    updated_at   = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UpdateUserUsername :one
UPDATE users
SET username = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateUserLanguages :one
UPDATE users
SET interface_language = COALESCE(NULLIF(sqlc.arg(interface_language)::text, ''), interface_language),
    primary_language   = sqlc.arg(primary_language),
    selected_languages = sqlc.arg(selected_languages)::text[],
    updated_at         = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: CreateMediaAsset :one
INSERT INTO media_assets (
    id, owner_id, purpose, storage_key, mime_type, size_bytes, status
) VALUES (
    $1, $2, $3, $4, $5, $6, 'pending'
)
RETURNING *;

-- name: GetMediaAssetByID :one
SELECT *
FROM media_assets
WHERE id = $1;

-- name: GetMediaAssetByIDForUpdate :one
SELECT *
FROM media_assets
WHERE id = $1
FOR UPDATE;

-- name: ConfirmMediaAsset :one
UPDATE media_assets
SET status = 'active', confirmed_at = $2
WHERE id = $1
RETURNING *;

-- name: MarkMediaAssetDeleted :exec
UPDATE media_assets
SET status = 'deleted'
WHERE id = $1;

-- name: SetUserAvatarMedia :exec
UPDATE users
SET avatar_media_id = $2, updated_at = NOW()
WHERE id = $1;

-- name: SetUserCoverMedia :exec
UPDATE users
SET cover_media_id = $2, updated_at = NOW()
WHERE id = $1;

-- name: ClaimStalePendingMediaAssets :many
WITH candidates AS (
    SELECT ma.id
    FROM media_assets ma
    WHERE ma.status = 'pending'
      AND ma.created_at < sqlc.arg(cutoff)::timestamptz
    ORDER BY ma.created_at ASC
    LIMIT sqlc.arg(batch_limit)
    FOR UPDATE SKIP LOCKED
)
UPDATE media_assets m
SET status = 'deleted'
FROM candidates c
WHERE m.id = c.id
  AND m.status = 'pending'
RETURNING m.id, m.storage_key;

-- name: ListDeletedMediaAssets :many
SELECT id, storage_key
FROM media_assets
WHERE status = 'deleted'
ORDER BY created_at ASC
LIMIT $1;

-- name: DeleteMediaAssetsByIDs :exec
DELETE FROM media_assets
WHERE id = ANY(sqlc.arg(ids)::uuid[])
  AND status = 'deleted';
