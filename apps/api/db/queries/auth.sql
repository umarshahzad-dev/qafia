-- name: CreateUser :one
INSERT INTO users (
    id, email, username, display_name, password_hash,
    role, status, email_verified, age_confirmed_at, terms_accepted_at,
    interface_language, primary_language, selected_languages, token_version
) VALUES (
    $1, $2, $3, $4, $5,
    'user', 'active', FALSE, $6, $7,
    'en', $8, $9, 1
)
RETURNING *;

-- name: CreateDefaultNotificationPreferences :exec
INSERT INTO notification_preferences (user_id)
VALUES ($1)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE email = lower($1);

-- name: GetUserByID :one
SELECT *
FROM users
WHERE id = $1;

-- name: GetUserByIDForShare :one
SELECT *
FROM users
WHERE id = $1
FOR SHARE;

-- name: CountActiveLanguagesByCodes :one
SELECT COUNT(*)
FROM languages
WHERE is_active = TRUE AND code = ANY(sqlc.arg(codes)::text[]);

-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (
    id, user_id, family_id, token_hash, expires_at, user_agent, ip_address
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetRefreshTokenByHashForUpdate :one
SELECT *
FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkRefreshTokenUsed :exec
UPDATE refresh_tokens
SET used_at = NOW()
WHERE id = $1;

-- name: RevokeRefreshTokenFamily :exec
UPDATE refresh_tokens
SET revoked_at = NOW()
WHERE family_id = $1 AND revoked_at IS NULL;

-- name: GetRefreshTokenFamilyByHash :one
SELECT family_id
FROM refresh_tokens
WHERE token_hash = $1;

-- name: GetRefreshTokenByHash :one
SELECT *
FROM refresh_tokens
WHERE token_hash = $1;

-- name: CreateAuthToken :one
INSERT INTO auth_tokens (
    id, user_id, purpose, token_hash, expires_at
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;

-- name: ConsumeActiveAuthTokensByUserPurpose :exec
UPDATE auth_tokens
SET consumed_at = $3
WHERE user_id = $1 AND purpose = $2 AND consumed_at IS NULL;

-- name: GetAuthTokenByHashForUpdate :one
SELECT *
FROM auth_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkUserEmailVerified :exec
UPDATE users
SET email_verified = TRUE, updated_at = NOW()
WHERE id = $1 AND email_verified = FALSE;

-- name: UpdateUserPasswordAndBumpTokenVersion :one
UPDATE users
SET password_hash = $2, token_version = token_version + 1, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: RevokeAllUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = $2
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: RevokeOtherUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = $3
WHERE user_id = $1 AND revoked_at IS NULL AND family_id <> $2;

-- name: GetUserByGoogleSub :one
SELECT *
FROM users
WHERE google_sub = $1;

-- name: LinkUserGoogleSub :one
UPDATE users
SET google_sub = $2, updated_at = NOW()
WHERE id = $1
  AND google_sub IS NULL
RETURNING *;

-- name: CreateGoogleUser :one
INSERT INTO users (
    id, email, username, display_name, password_hash, google_sub,
    role, status, email_verified, age_confirmed_at, terms_accepted_at,
    interface_language, primary_language, selected_languages, token_version
) VALUES (
    $1, $2, $3, $4, NULL, $5,
    'user', 'active', TRUE, $6, $7,
    'en', $8, $9, 1
)
RETURNING *;

-- name: LockUserPoemsForUpdate :many
SELECT id
FROM poems
WHERE author_id = $1
ORDER BY id
FOR UPDATE;

-- name: ListUserMediaStorageKeys :many
SELECT storage_key
FROM media_assets
WHERE owner_id = $1;

-- name: DecrementFollowersCountForDeletedUser :exec
WITH del AS (
    DELETE FROM follows
    WHERE follower_id = $1
    RETURNING following_id
),
locked AS (
    SELECT u.id
    FROM users u
    JOIN del ON del.following_id = u.id
    ORDER BY u.id
    FOR UPDATE OF u
)
UPDATE users u
SET followers_count = GREATEST(0, u.followers_count - 1)
FROM locked
WHERE u.id = locked.id;

-- name: DecrementFollowingCountForDeletedUser :exec
WITH del AS (
    DELETE FROM follows
    WHERE following_id = $1
    RETURNING follower_id
),
locked AS (
    SELECT u.id
    FROM users u
    JOIN del ON del.follower_id = u.id
    ORDER BY u.id
    FOR UPDATE OF u
)
UPDATE users u
SET following_count = GREATEST(0, u.following_count - 1)
FROM locked
WHERE u.id = locked.id;

-- name: DecrementPoemLikesCountForDeletedUser :exec
WITH del AS (
    DELETE FROM poem_likes
    WHERE user_id = $1
    RETURNING poem_id
),
locked AS (
    SELECT p.id
    FROM poems p
    JOIN del ON del.poem_id = p.id
    WHERE p.author_id <> $1
    ORDER BY p.id
    FOR UPDATE OF p
)
UPDATE poems p
SET likes_count = GREATEST(0, p.likes_count - 1)
FROM locked
WHERE p.id = locked.id;

-- name: DecrementPoemRepostsCountForDeletedUser :exec
WITH del AS (
    DELETE FROM reposts
    WHERE user_id = $1
    RETURNING poem_id
),
locked AS (
    SELECT p.id
    FROM poems p
    JOIN del ON del.poem_id = p.id
    WHERE p.author_id <> $1
    ORDER BY p.id
    FOR UPDATE OF p
)
UPDATE poems p
SET reposts_count = GREATEST(0, p.reposts_count - 1)
FROM locked
WHERE p.id = locked.id;

-- name: DecrementCommentLikesCountForDeletedUser :exec
WITH del AS (
    DELETE FROM comment_likes
    WHERE user_id = $1
    RETURNING comment_id
),
locked AS (
    SELECT c.id
    FROM comments c
    JOIN del ON del.comment_id = c.id
    JOIN poems p ON p.id = c.poem_id
    WHERE p.author_id <> $1
    ORDER BY c.id
    FOR UPDATE OF c
)
UPDATE comments c
SET likes_count = GREATEST(0, c.likes_count - 1)
FROM locked
WHERE c.id = locked.id;

-- name: DecrementCollectionsPoemsCountForDeletedUser :exec
WITH del AS (
    DELETE FROM collection_poems cp
    USING poems p, collections c
    WHERE cp.poem_id = p.id
      AND p.author_id = $1
      AND c.id = cp.collection_id
      AND c.owner_id <> $1
    RETURNING cp.collection_id
),
counts AS (
    SELECT collection_id, COUNT(*)::integer AS cnt
    FROM del
    GROUP BY collection_id
),
locked AS (
    SELECT c.id, cnt.cnt
    FROM collections c
    JOIN counts cnt ON cnt.collection_id = c.id
    ORDER BY c.id
    FOR UPDATE OF c
)
UPDATE collections c
SET poems_count = GREATEST(0, c.poems_count - locked.cnt),
    updated_at  = NOW()
FROM locked
WHERE c.id = locked.id;

-- name: DeleteUserRepliesOnOtherPoemsAndUpdateCounts :exec
WITH deleted_replies AS (
    DELETE FROM comments c
    USING poems p
    WHERE c.poem_id = p.id
      AND c.author_id = $1
      AND c.parent_id IS NOT NULL
      AND p.author_id <> $1
    RETURNING c.parent_id, c.poem_id
),
parent_counts AS (
    SELECT parent_id, COUNT(*)::integer AS cnt
    FROM deleted_replies
    GROUP BY parent_id
),
update_parents AS (
    UPDATE comments parent
    SET replies_count = GREATEST(0, parent.replies_count - pc.cnt)
    FROM parent_counts pc
    WHERE parent.id = pc.parent_id
),
poem_counts AS (
    SELECT poem_id, COUNT(*)::integer AS cnt
    FROM deleted_replies
    GROUP BY poem_id
)
UPDATE poems p
SET comments_count = GREATEST(0, p.comments_count - pc.cnt)
FROM poem_counts pc
WHERE p.id = pc.poem_id;

-- name: AnonymizeUserParentCommentsOnOtherPoems :exec
UPDATE comments c
SET author_id = NULL,
    is_deleted_author = TRUE,
    content = '[deleted]',
    updated_at = NOW()
FROM poems p
WHERE c.poem_id = p.id
  AND c.author_id = $1
  AND c.parent_id IS NULL
  AND c.replies_count > 0
  AND p.author_id <> $1;

-- name: DeleteUserLeafCommentsOnOtherPoemsAndUpdateCounts :exec
WITH deleted_comments AS (
    DELETE FROM comments c
    USING poems p
    WHERE c.poem_id = p.id
      AND c.author_id = $1
      AND c.parent_id IS NULL
      AND c.replies_count = 0
      AND p.author_id <> $1
    RETURNING c.poem_id
),
poem_counts AS (
    SELECT poem_id, COUNT(*)::integer AS cnt
    FROM deleted_comments
    GROUP BY poem_id
)
UPDATE poems p
SET comments_count = GREATEST(0, p.comments_count - pc.cnt)
FROM poem_counts pc
WHERE p.id = pc.poem_id;

-- name: DeleteUserByID :exec
DELETE FROM users
WHERE id = $1;

-- name: ListActiveMediaStorageKeysByIDs :many
SELECT id, storage_key
FROM media_assets
WHERE id = ANY(sqlc.arg(ids)::uuid[])
  AND status = 'active';
