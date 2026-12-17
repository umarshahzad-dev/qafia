-- name: GetUserByEmailForPromotion :one
SELECT id, email, username, role, email_verified
FROM users
WHERE email = lower(sqlc.arg(email)::text);

-- name: PromoteUserToAdmin :one
UPDATE users
SET role = 'admin', updated_at = NOW()
WHERE id = $1 AND email_verified = TRUE
RETURNING id, email, username, role;

-- name: ListAdminReportsOpen :many
SELECT
    r.id,
    r.reporter_id,
    r.target_type,
    r.target_id,
    r.reason,
    r.details,
    r.status,
    r.resolved_by,
    r.resolution_note,
    r.created_at,
    r.resolved_at,
    COALESCE(rep.username, '')::text AS reporter_username,
    COALESCE(rep.display_name, '')::text AS reporter_display_name,
    COALESCE(rep.role, '')::text AS reporter_role,
    COALESCE(rep.status, '')::text AS reporter_status,
    COALESCE(res.username, '')::text AS resolved_by_username,
    COALESCE(res.display_name, '')::text AS resolved_by_display_name,
    COALESCE(res.role, '')::text AS resolved_by_role,
    COALESCE(res.status, '')::text AS resolved_by_status
FROM reports r
LEFT JOIN users rep ON rep.id = r.reporter_id
LEFT JOIN users res ON res.id = r.resolved_by
WHERE r.status = 'open'
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (r.created_at, r.id) > (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY r.created_at ASC, r.id ASC
LIMIT sqlc.arg(page_limit);

-- name: ListAdminReportsClosed :many
SELECT
    r.id,
    r.reporter_id,
    r.target_type,
    r.target_id,
    r.reason,
    r.details,
    r.status,
    r.resolved_by,
    r.resolution_note,
    r.created_at,
    r.resolved_at,
    COALESCE(rep.username, '')::text AS reporter_username,
    COALESCE(rep.display_name, '')::text AS reporter_display_name,
    COALESCE(rep.role, '')::text AS reporter_role,
    COALESCE(rep.status, '')::text AS reporter_status,
    COALESCE(res.username, '')::text AS resolved_by_username,
    COALESCE(res.display_name, '')::text AS resolved_by_display_name,
    COALESCE(res.role, '')::text AS resolved_by_role,
    COALESCE(res.status, '')::text AS resolved_by_status
FROM reports r
LEFT JOIN users rep ON rep.id = r.reporter_id
LEFT JOIN users res ON res.id = r.resolved_by
WHERE r.status = sqlc.arg(status)::text
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (COALESCE(r.resolved_at, r.created_at), r.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY COALESCE(r.resolved_at, r.created_at) DESC, r.id DESC
LIMIT sqlc.arg(page_limit);

-- name: GetAdminReportByID :one
SELECT
    r.id,
    r.reporter_id,
    r.target_type,
    r.target_id,
    r.reason,
    r.details,
    r.status,
    r.resolved_by,
    r.resolution_note,
    r.created_at,
    r.resolved_at,
    COALESCE(rep.username, '')::text AS reporter_username,
    COALESCE(rep.display_name, '')::text AS reporter_display_name,
    COALESCE(rep.role, '')::text AS reporter_role,
    COALESCE(rep.status, '')::text AS reporter_status,
    COALESCE(res.username, '')::text AS resolved_by_username,
    COALESCE(res.display_name, '')::text AS resolved_by_display_name,
    COALESCE(res.role, '')::text AS resolved_by_role,
    COALESCE(res.status, '')::text AS resolved_by_status
FROM reports r
LEFT JOIN users rep ON rep.id = r.reporter_id
LEFT JOIN users res ON res.id = r.resolved_by
WHERE r.id = $1;

-- name: GetReportByIDForUpdate :one
SELECT *
FROM reports
WHERE id = $1
FOR UPDATE;

-- name: ReportExistsByID :one
SELECT EXISTS (
    SELECT 1
    FROM reports
    WHERE id = $1
)::boolean AS exists;

-- name: ListAdminPoemTargetsByIDs :many
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.status,
    p.is_hidden,
    u.username AS author_username,
    u.display_name AS author_display_name,
    u.role AS author_role,
    u.status AS author_status
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListAdminCommentTargetsByIDs :many
SELECT
    c.id,
    c.poem_id,
    c.author_id,
    c.content,
    c.is_hidden,
    c.is_deleted_author,
    COALESCE(u.username, '')::text AS author_username,
    COALESCE(u.display_name, '')::text AS author_display_name,
    COALESCE(u.role, '')::text AS author_role,
    COALESCE(u.status, '')::text AS author_status
FROM comments c
LEFT JOIN users u ON u.id = c.author_id
WHERE c.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListAdminUserTargetsByIDs :many
SELECT
    u.id,
    u.username,
    u.display_name,
    u.role,
    u.status,
    u.poems_count
FROM users u
WHERE u.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ResolveReport :one
UPDATE reports
SET status          = $2,
    resolved_by     = $3,
    resolution_note = $4,
    resolved_at     = $5
WHERE id = $1
RETURNING *;

-- name: SetPoemHidden :one
UPDATE poems
SET is_hidden  = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: AdjustUserPoemsCountForModeration :one
UPDATE users
SET poems_count = GREATEST(poems_count + sqlc.arg(delta)::integer, 0),
    updated_at  = NOW()
WHERE id = sqlc.arg(user_id)
RETURNING poems_count;

-- name: GetUserPoemsCount :one
SELECT poems_count
FROM users
WHERE id = $1;

-- name: GetCommentByIDForUpdate :one
SELECT *
FROM comments
WHERE id = $1
FOR UPDATE;

-- name: SetCommentHidden :one
UPDATE comments
SET is_hidden  = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: SetUserStatus :one
UPDATE users
SET status        = sqlc.arg(status)::text,
    token_version = CASE WHEN sqlc.arg(status)::text = 'suspended' THEN token_version + 1 ELSE token_version END,
    updated_at    = NOW()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: InsertAdminAuditLog :one
INSERT INTO admin_audit_logs (
    id,
    admin_id,
    action,
    target_type,
    target_id,
    report_id,
    reason
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: ListAdminAuditLogs :many
SELECT
    a.id,
    a.admin_id,
    a.action,
    a.target_type,
    a.target_id,
    a.report_id,
    a.reason,
    a.created_at,
    COALESCE(u.username, '')::text AS admin_username,
    COALESCE(u.display_name, '')::text AS admin_display_name,
    COALESCE(u.role, '')::text AS admin_role,
    COALESCE(u.status, '')::text AS admin_status
FROM admin_audit_logs a
LEFT JOIN users u ON u.id = a.admin_id
WHERE (sqlc.narg(action)::text IS NULL OR a.action = sqlc.narg(action)::text)
  AND (sqlc.narg(target_type)::text IS NULL OR a.target_type = sqlc.narg(target_type)::text)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (a.created_at, a.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit);
