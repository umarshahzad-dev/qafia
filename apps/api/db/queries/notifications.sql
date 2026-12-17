-- name: CheckNotificationEmitAllowed :one
SELECT
    EXISTS (
        SELECT 1
        FROM users r
        WHERE r.id = sqlc.arg(recipient_id)::uuid
          AND r.status = 'active'
    )::boolean AS recipient_active,
    (
        sqlc.narg(actor_id)::uuid IS NULL
        OR EXISTS (
            SELECT 1
            FROM users a
            WHERE a.id = sqlc.narg(actor_id)::uuid
              AND a.status = 'active'
              AND NOT EXISTS (
                  SELECT 1 FROM blocks b
                  WHERE (b.blocker_id = sqlc.arg(recipient_id)::uuid AND b.blocked_id = a.id)
                     OR (b.blocker_id = a.id AND b.blocked_id = sqlc.arg(recipient_id)::uuid)
              )
        )
    )::boolean AS actor_allowed;

-- name: InsertNotification :one
WITH inserted AS (
    INSERT INTO notifications (
        id,
        recipient_id,
        actor_id,
        type,
        target_type,
        target_id,
        metadata
    )
    SELECT
        sqlc.arg(id),
        r.id,
        sqlc.narg(actor_id),
        sqlc.arg(type),
        sqlc.arg(target_type),
        sqlc.arg(target_id),
        sqlc.arg(metadata)
    FROM users r
    WHERE r.id = sqlc.arg(recipient_id)
      AND r.status = 'active'
      AND (
          sqlc.narg(actor_id)::uuid IS NULL
          OR EXISTS (
              SELECT 1
              FROM users a
              WHERE a.id = sqlc.narg(actor_id)::uuid
                AND a.status = 'active'
                AND NOT EXISTS (
                    SELECT 1 FROM blocks b
                    WHERE (b.blocker_id = r.id AND b.blocked_id = a.id)
                       OR (b.blocker_id = a.id AND b.blocked_id = r.id)
                )
          )
      )
    RETURNING
        id,
        recipient_id,
        actor_id,
        type,
        target_type,
        target_id,
        metadata,
        read_at,
        created_at
)
SELECT
    inserted.id,
    inserted.recipient_id,
    inserted.actor_id,
    inserted.type,
    inserted.target_type,
    inserted.target_id,
    inserted.metadata,
    inserted.read_at,
    inserted.created_at,
    COALESCE(u.username, '')::text AS actor_username,
    COALESCE(u.display_name, '')::text AS actor_display_name,
    COALESCE(av.storage_key, '')::text AS actor_avatar_storage_key
FROM inserted
LEFT JOIN users u ON u.id = inserted.actor_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active';

-- name: ListNotificationsForRecipient :many
SELECT
    n.id,
    n.recipient_id,
    n.actor_id,
    n.type,
    n.target_type,
    n.target_id,
    n.metadata,
    n.read_at,
    n.created_at,
    COALESCE(u.username, '')::text AS actor_username,
    COALESCE(u.display_name, '')::text AS actor_display_name,
    COALESCE(av.storage_key, '')::text AS actor_avatar_storage_key
FROM notifications n
LEFT JOIN users u ON u.id = n.actor_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE n.recipient_id = sqlc.arg(recipient_id)
  AND (
      n.actor_id IS NULL
      OR (
          u.status = 'active'
          AND NOT EXISTS (
              SELECT 1 FROM blocks b
              WHERE (b.blocker_id = sqlc.arg(recipient_id) AND b.blocked_id = n.actor_id)
                 OR (b.blocker_id = n.actor_id AND b.blocked_id = sqlc.arg(recipient_id))
          )
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (n.created_at, n.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY n.created_at DESC, n.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountUnreadNotifications :one
SELECT COUNT(*)::int4 AS unread_count
FROM notifications n
LEFT JOIN users u ON u.id = n.actor_id
WHERE n.recipient_id = sqlc.arg(recipient_id)
  AND n.read_at IS NULL
  AND (
      n.actor_id IS NULL
      OR (
          u.status = 'active'
          AND NOT EXISTS (
              SELECT 1 FROM blocks b
              WHERE (b.blocker_id = sqlc.arg(recipient_id) AND b.blocked_id = n.actor_id)
                 OR (b.blocker_id = n.actor_id AND b.blocked_id = sqlc.arg(recipient_id))
          )
      )
  );

-- name: MarkNotificationRead :one
WITH updated AS (
    UPDATE notifications n
    SET read_at = COALESCE(n.read_at, NOW())
    WHERE n.id = sqlc.arg(notification_id)
      AND n.recipient_id = sqlc.arg(recipient_id)
      AND (
          n.actor_id IS NULL
          OR EXISTS (
              SELECT 1 FROM users u
              WHERE u.id = n.actor_id
                AND u.status = 'active'
                AND NOT EXISTS (
                    SELECT 1 FROM blocks b
                    WHERE (b.blocker_id = sqlc.arg(recipient_id) AND b.blocked_id = n.actor_id)
                       OR (b.blocker_id = n.actor_id AND b.blocked_id = sqlc.arg(recipient_id))
                )
          )
      )
    RETURNING
        n.id,
        n.recipient_id,
        n.actor_id,
        n.type,
        n.target_type,
        n.target_id,
        n.metadata,
        n.read_at,
        n.created_at
)
SELECT
    updated.id,
    updated.recipient_id,
    updated.actor_id,
    updated.type,
    updated.target_type,
    updated.target_id,
    updated.metadata,
    updated.read_at,
    updated.created_at,
    COALESCE(u.username, '')::text AS actor_username,
    COALESCE(u.display_name, '')::text AS actor_display_name,
    COALESCE(av.storage_key, '')::text AS actor_avatar_storage_key
FROM updated
LEFT JOIN users u ON u.id = updated.actor_id
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active';

-- name: MarkAllNotificationsRead :one
WITH updated AS (
    UPDATE notifications
    SET read_at = NOW()
    WHERE recipient_id = sqlc.arg(recipient_id)
      AND read_at IS NULL
    RETURNING 1
)
SELECT COUNT(*)::int4 AS marked_count
FROM updated;

-- name: GetNotificationPreferences :one
SELECT
    user_id,
    poem_liked,
    comment_created,
    comment_replied,
    comment_liked,
    poem_reposted,
    user_followed,
    ai_job_completed,
    updated_at
FROM notification_preferences
WHERE user_id = $1;

-- name: UpsertNotificationPreferences :one
INSERT INTO notification_preferences (
    user_id,
    poem_liked,
    comment_created,
    comment_replied,
    comment_liked,
    poem_reposted,
    user_followed,
    ai_job_completed
)
VALUES (
    sqlc.arg(user_id),
    COALESCE(sqlc.narg(poem_liked)::boolean, TRUE),
    COALESCE(sqlc.narg(comment_created)::boolean, TRUE),
    COALESCE(sqlc.narg(comment_replied)::boolean, TRUE),
    COALESCE(sqlc.narg(comment_liked)::boolean, TRUE),
    COALESCE(sqlc.narg(poem_reposted)::boolean, TRUE),
    COALESCE(sqlc.narg(user_followed)::boolean, TRUE),
    COALESCE(sqlc.narg(ai_job_completed)::boolean, TRUE)
)
ON CONFLICT (user_id) DO UPDATE SET
    poem_liked       = COALESCE(sqlc.narg(poem_liked)::boolean, notification_preferences.poem_liked),
    comment_created  = COALESCE(sqlc.narg(comment_created)::boolean, notification_preferences.comment_created),
    comment_replied  = COALESCE(sqlc.narg(comment_replied)::boolean, notification_preferences.comment_replied),
    comment_liked    = COALESCE(sqlc.narg(comment_liked)::boolean, notification_preferences.comment_liked),
    poem_reposted    = COALESCE(sqlc.narg(poem_reposted)::boolean, notification_preferences.poem_reposted),
    user_followed    = COALESCE(sqlc.narg(user_followed)::boolean, notification_preferences.user_followed),
    ai_job_completed = COALESCE(sqlc.narg(ai_job_completed)::boolean, notification_preferences.ai_job_completed),
    updated_at       = NOW()
RETURNING
    user_id,
    poem_liked,
    comment_created,
    comment_replied,
    comment_liked,
    poem_reposted,
    user_followed,
    ai_job_completed,
    updated_at;

-- name: DeleteNotificationsOlderThan90Days :one
WITH deleted AS (
    DELETE FROM notifications
    WHERE created_at < NOW() - INTERVAL '90 days'
    RETURNING 1
)
SELECT COUNT(*)::int8 AS deleted_count
FROM deleted;
