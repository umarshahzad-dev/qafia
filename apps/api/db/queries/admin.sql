-- name: GetUserByEmailForPromotion :one
SELECT id, email, username, role, email_verified
FROM users
WHERE email = lower(sqlc.arg(email)::text);

-- name: PromoteUserToAdmin :one
UPDATE users
SET role = 'admin', updated_at = NOW()
WHERE id = $1 AND email_verified = TRUE
RETURNING id, email, username, role;
