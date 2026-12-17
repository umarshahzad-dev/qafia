-- name: GetPoemForAIAnalysis :one
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.status,
    p.is_hidden
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.id = sqlc.arg(poem_id)
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND (
      p.author_id = sqlc.arg(actor_id)
      OR (
          p.status = 'published'
          AND NOT EXISTS (
              SELECT 1 FROM blocks b
              WHERE (b.blocker_id = sqlc.arg(actor_id) AND b.blocked_id = p.author_id)
                 OR (b.blocker_id = p.author_id AND b.blocked_id = sqlc.arg(actor_id))
          )
      )
  );

-- name: GetPoemForAIWorker :one
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.is_hidden
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.id = $1
  AND p.is_hidden = FALSE
  AND u.status = 'active';

-- name: GetFreshPoemAIAnalysis :one
SELECT
    poem_id,
    job_id,
    result,
    is_stale,
    analyzed_at,
    updated_at
FROM poem_ai_analyses
WHERE poem_id = $1
  AND is_stale = FALSE;

-- name: AcquireUserAIJobLock :exec
SELECT pg_advisory_xact_lock(hashtext(sqlc.arg(user_id)::uuid::text));

-- name: HasActiveAIJob :one
SELECT EXISTS (
    SELECT 1
    FROM ai_jobs
    WHERE user_id = $1
      AND status IN ('queued', 'processing')
)::boolean AS has_active;

-- name: InsertAIJob :one
INSERT INTO ai_jobs (
    id,
    user_id,
    poem_id,
    job_type,
    status,
    request_payload,
    provider,
    model
) VALUES (
    $1, $2, $3, $4, 'queued', $5, $6, $7
)
RETURNING *;

-- name: GetAIJobByID :one
SELECT *
FROM ai_jobs
WHERE id = $1;

-- name: GetAIJobByIDForUser :one
SELECT *
FROM ai_jobs
WHERE id = $1
  AND user_id = $2;

-- name: ListAIJobsByUser :many
SELECT *
FROM ai_jobs
WHERE user_id = sqlc.arg(user_id)
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (created_at, id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit);

-- name: MarkAIJobProcessing :one
UPDATE ai_jobs
SET status   = 'processing',
    attempts = attempts + 1
WHERE id = $1
  AND status IN ('queued', 'processing')
RETURNING *;

-- name: CompleteAIJob :one
UPDATE ai_jobs
SET status            = 'completed',
    result_payload    = $2,
    prompt_tokens     = $3,
    completion_tokens = $4,
    error_code        = NULL,
    error_message     = NULL,
    completed_at      = NOW()
WHERE id = $1
RETURNING *;

-- name: FailAIJob :one
UPDATE ai_jobs
SET status        = 'failed',
    error_code    = $2,
    error_message = $3,
    completed_at  = NOW()
WHERE id = $1
RETURNING *;

-- name: UpsertPoemAIAnalysis :one
INSERT INTO poem_ai_analyses (
    poem_id,
    job_id,
    result,
    is_stale,
    analyzed_at,
    updated_at
) VALUES (
    $1, $2, $3, FALSE, NOW(), NOW()
)
ON CONFLICT (poem_id) DO UPDATE SET
    job_id      = EXCLUDED.job_id,
    result      = EXCLUDED.result,
    is_stale    = FALSE,
    analyzed_at = NOW(),
    updated_at  = NOW()
RETURNING *;
