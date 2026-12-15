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
