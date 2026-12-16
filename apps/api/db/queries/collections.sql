-- name: LockUserForCollectionCreate :one
SELECT id, status, email_verified
FROM users
WHERE id = $1
FOR UPDATE;

-- name: CountUserCollections :one
SELECT COUNT(*)::int AS count
FROM collections
WHERE owner_id = $1;

-- name: CreateCollection :one
INSERT INTO collections (
    id,
    owner_id,
    name,
    description,
    is_public
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;

-- name: GetCollectionByIDForUpdate :one
SELECT *
FROM collections
WHERE id = $1
FOR UPDATE;

-- name: GetCollectionDetailHeaderByID :one
SELECT
    c.id,
    c.owner_id,
    c.name,
    c.description,
    c.is_public,
    c.poems_count,
    c.created_at,
    c.updated_at,
    u.username AS owner_username,
    u.display_name AS owner_display_name,
    u.primary_language AS owner_primary_language,
    u.status AS owner_status,
    COALESCE(av.storage_key, '')::text AS owner_avatar_storage_key,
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
FROM collections c
JOIN users u ON u.id = c.owner_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE c.id = sqlc.arg(id);

-- name: UpdateCollectionFields :one
UPDATE collections
SET name        = $2,
    description = $3,
    is_public   = $4,
    updated_at  = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteCollectionByID :exec
DELETE FROM collections
WHERE id = $1;

-- name: ListUserCollections :many
SELECT
    c.id,
    c.owner_id,
    c.name,
    c.description,
    c.is_public,
    c.poems_count,
    c.created_at,
    c.updated_at
FROM collections c
WHERE c.owner_id = sqlc.arg(owner_id)
  AND (sqlc.arg(include_private)::boolean OR c.is_public = TRUE)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (c.created_at, c.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(page_limit);

-- name: LockPoemForShare :one
SELECT id
FROM poems
WHERE id = $1
FOR SHARE;

-- name: GetPoemForCollectionAdd :one
SELECT
    p.id,
    p.author_id,
    p.status,
    p.is_hidden,
    u.status AS author_status,
    (
        sqlc.arg(actor_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.arg(actor_id)::uuid AND b.blocked_id = u.id)
               OR (b.blocker_id = u.id AND b.blocked_id = sqlc.arg(actor_id)::uuid)
        )
    )::boolean AS is_blocked
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.id = sqlc.arg(poem_id)
FOR SHARE OF p;

-- name: AddPoemToCollection :one
INSERT INTO collection_poems (collection_id, poem_id)
VALUES ($1, $2)
ON CONFLICT (collection_id, poem_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: IncrementCollectionPoemsCount :one
UPDATE collections
SET poems_count = poems_count + 1,
    updated_at  = NOW()
WHERE id = $1
RETURNING poems_count;

-- name: RemovePoemFromCollection :one
DELETE FROM collection_poems
WHERE collection_id = $1
  AND poem_id = $2
RETURNING 1::int AS deleted;

-- name: DecrementCollectionPoemsCount :one
UPDATE collections
SET poems_count = GREATEST(poems_count - 1, 0),
    updated_at  = NOW()
WHERE id = $1
RETURNING poems_count;

-- name: ListCollectionPoems :many
SELECT
    cp.added_at,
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
FROM collection_poems cp
JOIN poems p ON p.id = cp.poem_id
JOIN users u ON u.id = p.author_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE cp.collection_id = sqlc.arg(collection_id)
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND (
      sqlc.narg(viewer_id)::uuid IS NULL
      OR NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
             OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (cp.added_at, cp.poem_id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY cp.added_at DESC, cp.poem_id DESC
LIMIT sqlc.arg(page_limit);
