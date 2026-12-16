-- name: LockUsersForUpdateByIDs :many
SELECT id, status, followers_count, following_count
FROM users
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id ASC
FOR UPDATE;

-- name: InsertFollow :one
INSERT INTO follows (follower_id, following_id)
VALUES ($1, $2)
ON CONFLICT (follower_id, following_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: DeleteFollow :one
DELETE FROM follows
WHERE follower_id = $1
  AND following_id = $2
RETURNING 1::int AS deleted;

-- name: IncrementUserFollowingCount :one
UPDATE users
SET following_count = following_count + 1,
    updated_at      = NOW()
WHERE id = $1
RETURNING following_count;

-- name: DecrementUserFollowingCount :one
UPDATE users
SET following_count = GREATEST(following_count - 1, 0),
    updated_at      = NOW()
WHERE id = $1
RETURNING following_count;

-- name: IncrementUserFollowersCount :one
UPDATE users
SET followers_count = followers_count + 1,
    updated_at      = NOW()
WHERE id = $1
RETURNING followers_count;

-- name: DecrementUserFollowersCount :one
UPDATE users
SET followers_count = GREATEST(followers_count - 1, 0),
    updated_at      = NOW()
WHERE id = $1
RETURNING followers_count;

-- name: ListFollowersByUser :many
SELECT
    f.created_at AS followed_at,
    u.id,
    u.username,
    u.display_name,
    u.bio,
    u.primary_language,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM follows vf
            WHERE vf.follower_id = sqlc.narg(viewer_id)::uuid
              AND vf.following_id = u.id
        )
    )::boolean AS is_following
FROM follows f
JOIN users u ON u.id = f.follower_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE f.following_id = sqlc.arg(target_user_id)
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
      OR (f.created_at, f.follower_id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY f.created_at DESC, f.follower_id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListFollowingByUser :many
SELECT
    f.created_at AS followed_at,
    u.id,
    u.username,
    u.display_name,
    u.bio,
    u.primary_language,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM follows vf
            WHERE vf.follower_id = sqlc.narg(viewer_id)::uuid
              AND vf.following_id = u.id
        )
    )::boolean AS is_following
FROM follows f
JOIN users u ON u.id = f.following_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE f.follower_id = sqlc.arg(target_user_id)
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
      OR (f.created_at, f.following_id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY f.created_at DESC, f.following_id DESC
LIMIT sqlc.arg(page_limit);

-- name: GetPoemForSocialAction :one
SELECT
    p.id,
    p.author_id,
    p.title,
    p.status,
    p.is_hidden,
    p.likes_count,
    p.reposts_count,
    p.comments_count,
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
FOR UPDATE OF p;

-- name: GetPoemForSocialRead :one
SELECT
    p.id,
    p.author_id,
    p.title,
    p.status,
    p.is_hidden,
    u.status AS author_status,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> u.id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
               OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
        )
    )::boolean AS is_blocked
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.id = sqlc.arg(poem_id);

-- name: InsertPoemLike :one
INSERT INTO poem_likes (user_id, poem_id)
VALUES ($1, $2)
ON CONFLICT (user_id, poem_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: DeletePoemLike :one
DELETE FROM poem_likes
WHERE user_id = $1
  AND poem_id = $2
RETURNING 1::int AS deleted;

-- name: IncrementPoemLikesCount :one
UPDATE poems
SET likes_count = likes_count + 1
WHERE id = $1
RETURNING likes_count;

-- name: DecrementPoemLikesCount :one
UPDATE poems
SET likes_count = GREATEST(likes_count - 1, 0)
WHERE id = $1
RETURNING likes_count;

-- name: InsertRepost :one
INSERT INTO reposts (id, user_id, poem_id)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, poem_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: DeleteRepost :one
DELETE FROM reposts
WHERE user_id = $1
  AND poem_id = $2
RETURNING 1::int AS deleted;

-- name: IncrementPoemRepostsCount :one
UPDATE poems
SET reposts_count = reposts_count + 1
WHERE id = $1
RETURNING reposts_count;

-- name: DecrementPoemRepostsCount :one
UPDATE poems
SET reposts_count = GREATEST(reposts_count - 1, 0)
WHERE id = $1
RETURNING reposts_count;

-- name: GetCommentPoemID :one
SELECT poem_id
FROM comments
WHERE id = $1;

-- name: GetCommentWithPoemForUpdate :one
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.reply_to_user_id,
    c.content,
    c.is_deleted_author,
    c.is_hidden,
    c.likes_count,
    c.replies_count,
    c.created_at,
    c.updated_at,
    p.author_id AS poem_author_id,
    p.title AS poem_title,
    p.status AS poem_status,
    p.is_hidden AS poem_is_hidden,
    pa.status AS poem_author_status,
    COALESCE(ca.status, '')::text AS comment_author_status,
    (
        sqlc.arg(actor_id)::uuid <> pa.id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.arg(actor_id)::uuid AND b.blocked_id = pa.id)
               OR (b.blocker_id = pa.id AND b.blocked_id = sqlc.arg(actor_id)::uuid)
        )
    )::boolean AS is_poem_author_blocked,
    (
        c.author_id IS NOT NULL
        AND sqlc.arg(actor_id)::uuid <> c.author_id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.arg(actor_id)::uuid AND b.blocked_id = c.author_id)
               OR (b.blocker_id = c.author_id AND b.blocked_id = sqlc.arg(actor_id)::uuid)
        )
    )::boolean AS is_comment_author_blocked
FROM comments c
JOIN poems p ON p.id = c.poem_id
JOIN users pa ON pa.id = p.author_id
LEFT JOIN users ca ON ca.id = c.author_id
WHERE c.id = sqlc.arg(comment_id)
FOR UPDATE OF c;

-- name: GetCommentForReplyTargetForUpdate :one
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.is_deleted_author,
    c.is_hidden,
    COALESCE(ca.status, '')::text AS author_status,
    (
        c.author_id IS NOT NULL
        AND sqlc.arg(actor_id)::uuid <> c.author_id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.arg(actor_id)::uuid AND b.blocked_id = c.author_id)
               OR (b.blocker_id = c.author_id AND b.blocked_id = sqlc.arg(actor_id)::uuid)
        )
    )::boolean AS is_author_blocked
FROM comments c
LEFT JOIN users ca ON ca.id = c.author_id
WHERE c.id = sqlc.arg(comment_id)
FOR UPDATE OF c;

-- name: GetParentCommentForRead :one
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.is_deleted_author,
    c.is_hidden,
    p.author_id AS poem_author_id,
    p.status AS poem_status,
    p.is_hidden AS poem_is_hidden,
    pa.status AS poem_author_status,
    COALESCE(ca.status, '')::text AS comment_author_status,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> pa.id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = pa.id)
               OR (b.blocker_id = pa.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
        )
    )::boolean AS is_poem_author_blocked,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND c.author_id IS NOT NULL
        AND sqlc.narg(viewer_id)::uuid <> c.author_id
        AND EXISTS (
            SELECT 1 FROM blocks b
            WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = c.author_id)
               OR (b.blocker_id = c.author_id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
        )
    )::boolean AS is_comment_author_blocked
FROM comments c
JOIN poems p ON p.id = c.poem_id
JOIN users pa ON pa.id = p.author_id
LEFT JOIN users ca ON ca.id = c.author_id
WHERE c.id = sqlc.arg(comment_id);

-- name: GetCommentDetailByID :one
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.reply_to_user_id,
    c.content,
    c.is_deleted_author,
    c.likes_count,
    c.replies_count,
    c.created_at,
    c.updated_at,
    COALESCE(a.username, '')::text AS author_username,
    COALESCE(a.display_name, '')::text AS author_display_name,
    COALESCE(a_av.storage_key, '')::text AS author_avatar_storage_key,
    COALESCE(rtu.username, '')::text AS reply_to_username,
    COALESCE(rtu.display_name, '')::text AS reply_to_display_name,
    COALESCE(rtu_av.storage_key, '')::text AS reply_to_avatar_storage_key,
    (
        c.reply_to_user_id IS NOT NULL
        AND rtu.id IS NOT NULL
        AND rtu.status = 'active'
        AND (
            sqlc.narg(viewer_id)::uuid IS NULL
            OR NOT EXISTS (
                SELECT 1 FROM blocks b
                WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = rtu.id)
                   OR (b.blocker_id = rtu.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
            )
        )
    )::boolean AS reply_to_user_visible,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM comment_likes cl
            WHERE cl.user_id = sqlc.narg(viewer_id)::uuid
              AND cl.comment_id = c.id
        )
    )::boolean AS is_liked
FROM comments c
LEFT JOIN users a ON a.id = c.author_id
LEFT JOIN media_assets a_av ON a_av.id = a.avatar_media_id AND a_av.status = 'active'
LEFT JOIN users rtu ON rtu.id = c.reply_to_user_id
LEFT JOIN media_assets rtu_av ON rtu_av.id = rtu.avatar_media_id AND rtu_av.status = 'active'
WHERE c.id = sqlc.arg(comment_id);

-- name: ListTopLevelCommentsByPoem :many
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.reply_to_user_id,
    c.content,
    c.is_deleted_author,
    c.likes_count,
    c.replies_count,
    c.created_at,
    c.updated_at,
    COALESCE(a.username, '')::text AS author_username,
    COALESCE(a.display_name, '')::text AS author_display_name,
    COALESCE(a_av.storage_key, '')::text AS author_avatar_storage_key,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM comment_likes cl
            WHERE cl.user_id = sqlc.narg(viewer_id)::uuid
              AND cl.comment_id = c.id
        )
    )::boolean AS is_liked
FROM comments c
LEFT JOIN users a ON a.id = c.author_id
LEFT JOIN media_assets a_av ON a_av.id = a.avatar_media_id AND a_av.status = 'active'
WHERE c.poem_id = sqlc.arg(poem_id)
  AND c.parent_id IS NULL
  AND c.is_hidden = FALSE
  AND (
      c.is_deleted_author = TRUE
      OR (
          c.author_id IS NOT NULL
          AND a.status = 'active'
          AND (
              sqlc.narg(viewer_id)::uuid IS NULL
              OR NOT EXISTS (
                  SELECT 1 FROM blocks b
                  WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = c.author_id)
                     OR (b.blocker_id = c.author_id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
              )
          )
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (c.created_at, c.id) > (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY c.created_at ASC, c.id ASC
LIMIT sqlc.arg(page_limit);

-- name: ListRepliesByParentComment :many
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.parent_id,
    c.reply_to_user_id,
    c.content,
    c.is_deleted_author,
    c.likes_count,
    c.replies_count,
    c.created_at,
    c.updated_at,
    COALESCE(a.username, '')::text AS author_username,
    COALESCE(a.display_name, '')::text AS author_display_name,
    COALESCE(a_av.storage_key, '')::text AS author_avatar_storage_key,
    COALESCE(rtu.username, '')::text AS reply_to_username,
    COALESCE(rtu.display_name, '')::text AS reply_to_display_name,
    COALESCE(rtu_av.storage_key, '')::text AS reply_to_avatar_storage_key,
    (
        c.reply_to_user_id IS NOT NULL
        AND rtu.id IS NOT NULL
        AND rtu.status = 'active'
        AND (
            sqlc.narg(viewer_id)::uuid IS NULL
            OR NOT EXISTS (
                SELECT 1 FROM blocks b
                WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = rtu.id)
                   OR (b.blocker_id = rtu.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
            )
        )
    )::boolean AS reply_to_user_visible,
    (
        sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND EXISTS (
            SELECT 1 FROM comment_likes cl
            WHERE cl.user_id = sqlc.narg(viewer_id)::uuid
              AND cl.comment_id = c.id
        )
    )::boolean AS is_liked
FROM comments c
LEFT JOIN users a ON a.id = c.author_id
LEFT JOIN media_assets a_av ON a_av.id = a.avatar_media_id AND a_av.status = 'active'
LEFT JOIN users rtu ON rtu.id = c.reply_to_user_id
LEFT JOIN media_assets rtu_av ON rtu_av.id = rtu.avatar_media_id AND rtu_av.status = 'active'
WHERE c.parent_id = sqlc.arg(parent_id)
  AND c.is_hidden = FALSE
  AND (
      c.is_deleted_author = TRUE
      OR (
          c.author_id IS NOT NULL
          AND a.status = 'active'
          AND (
              sqlc.narg(viewer_id)::uuid IS NULL
              OR NOT EXISTS (
                  SELECT 1 FROM blocks b
                  WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = c.author_id)
                     OR (b.blocker_id = c.author_id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
              )
          )
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (c.created_at, c.id) > (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY c.created_at ASC, c.id ASC
LIMIT sqlc.arg(page_limit);

-- name: CreateComment :one
INSERT INTO comments (
    id,
    poem_id,
    author_id,
    parent_id,
    reply_to_user_id,
    content
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: UpdateCommentContent :one
UPDATE comments
SET content    = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: AnonymizeComment :exec
UPDATE comments
SET author_id         = NULL,
    is_deleted_author = TRUE,
    content           = '[deleted]',
    likes_count       = 0,
    updated_at        = NOW()
WHERE id = $1;

-- name: DeleteCommentLikesByCommentID :exec
DELETE FROM comment_likes
WHERE comment_id = $1;

-- name: DeleteCommentByID :exec
DELETE FROM comments
WHERE id = $1;

-- name: IncrementPoemCommentsCount :one
UPDATE poems
SET comments_count = comments_count + 1
WHERE id = $1
RETURNING comments_count;

-- name: DecrementPoemCommentsCount :one
UPDATE poems
SET comments_count = GREATEST(comments_count - 1, 0)
WHERE id = $1
RETURNING comments_count;

-- name: IncrementCommentRepliesCount :one
UPDATE comments
SET replies_count = replies_count + 1
WHERE id = $1
RETURNING replies_count;

-- name: DecrementCommentRepliesCount :one
UPDATE comments
SET replies_count = GREATEST(replies_count - 1, 0)
WHERE id = $1
RETURNING replies_count;

-- name: InsertCommentLike :one
INSERT INTO comment_likes (user_id, comment_id)
VALUES ($1, $2)
ON CONFLICT (user_id, comment_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: DeleteCommentLike :one
DELETE FROM comment_likes
WHERE user_id = $1
  AND comment_id = $2
RETURNING 1::int AS deleted;

-- name: IncrementCommentLikesCount :one
UPDATE comments
SET likes_count = likes_count + 1
WHERE id = $1
RETURNING likes_count;

-- name: DecrementCommentLikesCount :one
UPDATE comments
SET likes_count = GREATEST(likes_count - 1, 0)
WHERE id = $1
RETURNING likes_count;

-- name: InsertBlock :one
INSERT INTO blocks (blocker_id, blocked_id)
VALUES ($1, $2)
ON CONFLICT (blocker_id, blocked_id) DO NOTHING
RETURNING 1::int AS inserted;

-- name: DeleteBlock :one
DELETE FROM blocks
WHERE blocker_id = $1
  AND blocked_id = $2
RETURNING 1::int AS deleted;

-- name: ListBlockedUsersByBlocker :many
SELECT
    b.created_at AS blocked_at,
    u.id,
    u.username,
    u.display_name,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key
FROM blocks b
JOIN users u ON u.id = b.blocked_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE b.blocker_id = sqlc.arg(blocker_id)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (b.created_at, b.blocked_id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY b.created_at DESC, b.blocked_id DESC
LIMIT sqlc.arg(page_limit);

-- name: CheckReportableUser :one
SELECT EXISTS (
    SELECT 1
    FROM users u
    WHERE u.id = $1
      AND u.status = 'active'
)::boolean AS exists;

-- name: CheckReportablePoem :one
SELECT EXISTS (
    SELECT 1
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE p.id = $1
      AND p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
)::boolean AS exists;

-- name: CheckReportableComment :one
SELECT EXISTS (
    SELECT 1
    FROM comments c
    JOIN poems p ON p.id = c.poem_id
    JOIN users pa ON pa.id = p.author_id
    JOIN users ca ON ca.id = c.author_id
    WHERE c.id = $1
      AND c.is_hidden = FALSE
      AND c.is_deleted_author = FALSE
      AND ca.status = 'active'
      AND p.status = 'published'
      AND p.is_hidden = FALSE
      AND pa.status = 'active'
)::boolean AS exists;

-- name: CreateReport :one
INSERT INTO reports (
    id,
    reporter_id,
    target_type,
    target_id,
    reason,
    details,
    status
) VALUES (
    $1, $2, $3, $4, $5, $6, 'open'
)
RETURNING *;
