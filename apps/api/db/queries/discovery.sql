-- name: ListForYouHotPoemsFast :many
WITH viewer_blocks AS MATERIALIZED (
    SELECT blocked_id AS user_id FROM blocks
    WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL AND blocker_id = sqlc.narg(viewer_id)::uuid
    UNION ALL
    SELECT blocker_id AS user_id FROM blocks
    WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL AND blocked_id = sqlc.narg(viewer_id)::uuid
),
suspended_users AS MATERIALIZED (
    SELECT id FROM users WHERE status <> 'active'
),
raw_candidates AS (
    SELECT p.id, p.author_id, p.language, p.published_at, p.likes_count, p.comments_count, p.reposts_count
    FROM poems p
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND p.published_at >= sqlc.arg(anchor_ts)::timestamptz - INTERVAL '10 hours'
      AND (p.published_at - sqlc.arg(anchor_ts)::timestamptz) <= INTERVAL '0 seconds'
    UNION ALL
    SELECT p.id, p.author_id, p.language, p.published_at, p.likes_count, p.comments_count, p.reposts_count
    FROM poems p
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND (1 + 2 * p.likes_count + 3 * p.comments_count + 4 * p.reposts_count) >= 20
      AND p.published_at >= sqlc.arg(anchor_ts)::timestamptz - INTERVAL '28 hours'
      AND p.published_at < sqlc.arg(anchor_ts)::timestamptz - INTERVAL '10 hours'
    UNION ALL
    SELECT p.id, p.author_id, p.language, p.published_at, p.likes_count, p.comments_count, p.reposts_count
    FROM poems p
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND (1 + 2 * p.likes_count + 3 * p.comments_count + 4 * p.reposts_count) >= 80
      AND p.published_at >= sqlc.arg(anchor_ts)::timestamptz - INTERVAL '30 days'
      AND p.published_at < sqlc.arg(anchor_ts)::timestamptz - INTERVAL '28 hours'
),
candidate_poems AS (
    SELECT
        p.id,
        p.published_at,
        (
            (
                CASE
                    WHEN p.language = sqlc.arg(primary_lang)::text THEN 2.0::float8
                    WHEN p.language = ANY(sqlc.arg(selected_langs)::text[]) THEN 1.3::float8
                    ELSE 0.4::float8
                END
                * CASE WHEN f.following_id IS NOT NULL THEN 1.5::float8 ELSE 1.0::float8 END
                * (1.0::float8 + 2.0::float8 * p.likes_count::float8 + 3.0::float8 * p.comments_count::float8 + 4.0::float8 * p.reposts_count::float8)
            ) / POWER(GREATEST(EXTRACT(EPOCH FROM (sqlc.arg(anchor_ts)::timestamptz - p.published_at))::float8 / 3600.0::float8, 0.0::float8) + 2.0::float8, 1.5::float8)
        )::float8 AS rank_score
    FROM raw_candidates p
    LEFT JOIN follows f
        ON sqlc.narg(viewer_id)::uuid IS NOT NULL
       AND f.follower_id = sqlc.narg(viewer_id)::uuid
       AND f.following_id = p.author_id
    WHERE p.author_id <> ALL(ARRAY(SELECT user_id FROM viewer_blocks))
      AND p.author_id <> ALL(ARRAY(SELECT id FROM suspended_users))
)
SELECT c.id, c.rank_score, c.published_at
FROM candidate_poems c
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR c.rank_score < sqlc.narg(cursor_score)::float8
    OR (c.rank_score = sqlc.narg(cursor_score)::float8 AND c.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY c.rank_score DESC, c.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListForYouHotPoems :many
WITH viewer_blocks AS MATERIALIZED (
    SELECT blocked_id AS user_id FROM blocks
    WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL AND blocker_id = sqlc.narg(viewer_id)::uuid
    UNION ALL
    SELECT blocker_id AS user_id FROM blocks
    WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL AND blocked_id = sqlc.narg(viewer_id)::uuid
),
suspended_users AS MATERIALIZED (
    SELECT id FROM users WHERE status <> 'active'
),
candidate_poems AS (
    SELECT
        p.id,
        p.published_at,
        (
            (
                CASE
                    WHEN p.language = sqlc.arg(primary_lang)::text THEN 2.0::float8
                    WHEN p.language = ANY(sqlc.arg(selected_langs)::text[]) THEN 1.3::float8
                    ELSE 0.4::float8
                END
                * CASE WHEN f.following_id IS NOT NULL THEN 1.5::float8 ELSE 1.0::float8 END
                * (1.0::float8 + 2.0::float8 * p.likes_count::float8 + 3.0::float8 * p.comments_count::float8 + 4.0::float8 * p.reposts_count::float8)
            ) / POWER(GREATEST(EXTRACT(EPOCH FROM (sqlc.arg(anchor_ts)::timestamptz - p.published_at))::float8 / 3600.0::float8, 0.0::float8) + 2.0::float8, 1.5::float8)
        )::float8 AS rank_score
    FROM poems p
    LEFT JOIN follows f
        ON sqlc.narg(viewer_id)::uuid IS NOT NULL
       AND f.follower_id = sqlc.narg(viewer_id)::uuid
       AND f.following_id = p.author_id
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND p.published_at >= sqlc.arg(anchor_ts)::timestamptz - INTERVAL '30 days'
      AND (p.published_at - sqlc.arg(anchor_ts)::timestamptz) <= INTERVAL '0 seconds'
      AND p.author_id <> ALL(ARRAY(SELECT user_id FROM viewer_blocks))
      AND p.author_id <> ALL(ARRAY(SELECT id FROM suspended_users))
)
SELECT c.id, c.rank_score, c.published_at
FROM candidate_poems c
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR c.rank_score < sqlc.narg(cursor_score)::float8
    OR (c.rank_score = sqlc.narg(cursor_score)::float8 AND c.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY c.rank_score DESC, c.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListForYouArchivePoems :many
SELECT p.id, p.published_at
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
  AND p.published_at < sqlc.arg(anchor_ts)::timestamptz - INTERVAL '30 days'
  AND (
      sqlc.narg(viewer_id)::uuid IS NULL
      OR NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = p.author_id)
             OR (b.blocker_id = p.author_id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (p.published_at, p.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY p.published_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListFollowingFeedItems :many
WITH feed_events AS (
    SELECT
        'poem'::text AS item_type,
        p.id AS poem_id,
        p.author_id AS actor_id,
        NULL::uuid AS reposted_by,
        p.published_at AS activity_at,
        p.id AS item_id
    FROM poems p
    JOIN users author ON author.id = p.author_id AND author.status = 'active'
    JOIN follows f ON f.following_id = p.author_id AND f.follower_id = sqlc.arg(viewer_id)::uuid
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
    UNION ALL
    SELECT
        'repost'::text AS item_type,
        r.poem_id AS poem_id,
        p.author_id AS actor_id,
        r.user_id AS reposted_by,
        r.created_at AS activity_at,
        r.id AS item_id
    FROM reposts r
    JOIN users reposter ON reposter.id = r.user_id AND reposter.status = 'active'
    JOIN follows f ON f.following_id = r.user_id AND f.follower_id = sqlc.arg(viewer_id)::uuid
    JOIN poems p ON p.id = r.poem_id AND p.status = 'published' AND p.is_hidden = FALSE
    JOIN users author ON author.id = p.author_id AND author.status = 'active'
)
SELECT
    fe.item_type,
    fe.poem_id,
    fe.actor_id,
    fe.reposted_by,
    fe.activity_at,
    fe.item_id
FROM feed_events fe
WHERE NOT EXISTS (
    SELECT 1 FROM blocks b
    WHERE (b.blocker_id = sqlc.arg(viewer_id)::uuid AND b.blocked_id = fe.actor_id)
       OR (b.blocker_id = fe.actor_id AND b.blocked_id = sqlc.arg(viewer_id)::uuid)
)
  AND (
      fe.reposted_by IS NULL
      OR NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE (b.blocker_id = sqlc.arg(viewer_id)::uuid AND b.blocked_id = fe.reposted_by)
             OR (b.blocker_id = fe.reposted_by AND b.blocked_id = sqlc.arg(viewer_id)::uuid)
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (fe.activity_at, fe.item_id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY fe.activity_at DESC, fe.item_id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListExploreRecentPoems :many
SELECT p.id, p.published_at
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
  AND (
      sqlc.narg(normalized_tag)::text IS NULL
      OR EXISTS (
          SELECT 1
          FROM poem_hashtags ph
          JOIN hashtags h ON h.id = ph.hashtag_id
          WHERE ph.poem_id = p.id
            AND h.normalized_tag = sqlc.narg(normalized_tag)::text
      )
  )
  AND (
      sqlc.narg(viewer_id)::uuid IS NULL
      OR NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = p.author_id)
             OR (b.blocker_id = p.author_id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
      )
  )
  AND (
      sqlc.narg(cursor_ts)::timestamptz IS NULL
      OR (p.published_at, p.id) < (sqlc.narg(cursor_ts)::timestamptz, sqlc.narg(cursor_id)::uuid)
  )
ORDER BY p.published_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListExplorePopularPoems :many
WITH candidate_poems AS (
    SELECT
        p.id,
        p.published_at,
        (
            (1.0::float8 + 2.0::float8 * p.likes_count::float8 + 3.0::float8 * p.comments_count::float8 + 4.0::float8 * p.reposts_count::float8)
            / POWER(GREATEST(EXTRACT(EPOCH FROM (sqlc.arg(anchor_ts)::timestamptz - p.published_at))::float8 / 3600.0::float8, 0.0::float8) + 2.0::float8, 1.5::float8)
        )::float8 AS pop_score
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
      AND p.published_at <= sqlc.arg(anchor_ts)::timestamptz
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND (
          sqlc.narg(normalized_tag)::text IS NULL
          OR EXISTS (
              SELECT 1
              FROM poem_hashtags ph
              JOIN hashtags h ON h.id = ph.hashtag_id
              WHERE ph.poem_id = p.id
                AND h.normalized_tag = sqlc.narg(normalized_tag)::text
          )
      )
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = sqlc.narg(viewer_id)::uuid
            AND b.blocked_id = p.author_id
      )
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = p.author_id
            AND b.blocked_id = sqlc.narg(viewer_id)::uuid
      )
)
SELECT c.id, c.pop_score, c.published_at
FROM candidate_poems c
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR c.pop_score < sqlc.narg(cursor_score)::float8
    OR (c.pop_score = sqlc.narg(cursor_score)::float8 AND c.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY c.pop_score DESC, c.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListTrendingHashtags24h :many
SELECT
    h.normalized_tag,
    h.display_tag,
    COUNT(DISTINCT p.id)::int4 AS poem_count,
    SUM(1 + p.likes_count + p.comments_count + p.reposts_count)::int8 AS engagement_score
FROM poem_hashtags ph
JOIN hashtags h ON h.id = ph.hashtag_id
JOIN poems p ON p.id = ph.poem_id
JOIN users u ON u.id = p.author_id
WHERE p.language = sqlc.arg(lang)::text
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND p.published_at >= NOW() - INTERVAL '24 hours'
GROUP BY h.id, h.normalized_tag, h.display_tag
ORDER BY engagement_score DESC, poem_count DESC, h.normalized_tag ASC
LIMIT 10;

-- name: ListTrendingPoemIDs24h :many
SELECT p.id
FROM poems p
JOIN users u ON u.id = p.author_id
WHERE p.language = sqlc.arg(lang)::text
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND p.published_at >= NOW() - INTERVAL '24 hours'
ORDER BY (1 + 2 * p.likes_count + 3 * p.comments_count + 4 * p.reposts_count) DESC,
         p.published_at DESC,
         p.id DESC
LIMIT 20;

-- name: ListDiscoverWriters :many
WITH ranked_writers AS (
    SELECT
        u.id,
        u.username,
        u.display_name,
        u.bio,
        u.primary_language,
        u.selected_languages,
        u.poems_count,
        u.followers_count,
        COALESCE(av.storage_key, '')::text AS avatar_storage_key,
        (
            CASE WHEN u.primary_language = sqlc.arg(primary_lang)::text THEN 2.0 ELSE 1.0 END
            + LEAST(u.poems_count, 20) * 0.15
            + CASE WHEN u.followers_count < 50 THEN 0.75 ELSE 0.0 END
        )::float8 AS writer_score
    FROM users u
    LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
    WHERE u.status = 'active'
      AND u.poems_count > 0
      AND u.selected_languages && sqlc.arg(target_langs)::text[]
      AND (sqlc.narg(viewer_id)::uuid IS NULL OR u.id <> sqlc.narg(viewer_id)::uuid)
      AND (
          sqlc.narg(viewer_id)::uuid IS NULL
          OR NOT EXISTS (
              SELECT 1 FROM follows f
              WHERE f.follower_id = sqlc.narg(viewer_id)::uuid
                AND f.following_id = u.id
          )
      )
      AND (
          sqlc.narg(viewer_id)::uuid IS NULL
          OR NOT EXISTS (
              SELECT 1 FROM blocks b
              WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
                 OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
          )
      )
)
SELECT
    w.id,
    w.username,
    w.display_name,
    w.bio,
    w.primary_language,
    w.selected_languages,
    w.poems_count,
    w.followers_count,
    w.avatar_storage_key,
    w.writer_score
FROM ranked_writers w
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR w.writer_score < sqlc.narg(cursor_score)::float8
    OR (w.writer_score = sqlc.narg(cursor_score)::float8 AND w.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY w.writer_score DESC, w.id DESC
LIMIT sqlc.arg(page_limit);

-- name: SearchPoems :many
WITH fts_matches AS MATERIALIZED (
    SELECT
        p.id,
        (
            1.0::float8
            + CASE
                WHEN to_tsvector('simple', p.title) @@ plainto_tsquery('simple', sqlc.arg(norm_query)::text) THEN 1.5::float8
                ELSE 0.0::float8
              END
            + LN(1.0::float8 + p.likes_count::float8 + 2.0::float8 * p.comments_count::float8 + 2.0::float8 * p.reposts_count::float8) * 0.2::float8
        )::float8 AS relevance
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND p.search_vector @@ plainto_tsquery('simple', sqlc.arg(norm_query)::text)
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = sqlc.narg(viewer_id)::uuid
            AND b.blocked_id = p.author_id
      )
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = p.author_id
            AND b.blocked_id = sqlc.narg(viewer_id)::uuid
      )
),
trgm_fallback AS (
    SELECT
        p.id,
        similarity(lower(p.title), sqlc.arg(norm_query)::text)::float8 AS relevance
    FROM poems p
    JOIN users u ON u.id = p.author_id
    WHERE NOT EXISTS (SELECT 1 FROM fts_matches)
      AND p.status = 'published'
      AND p.is_hidden = FALSE
      AND u.status = 'active'
      AND (sqlc.narg(lang_filter)::text IS NULL OR p.language = sqlc.narg(lang_filter)::text)
      AND lower(p.title) % sqlc.arg(norm_query)::text
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = sqlc.narg(viewer_id)::uuid
            AND b.blocked_id = p.author_id
      )
      AND NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
            AND b.blocker_id = p.author_id
            AND b.blocked_id = sqlc.narg(viewer_id)::uuid
      )
),
matched_poems AS (
    SELECT id, relevance FROM fts_matches
    UNION ALL
    SELECT id, relevance FROM trgm_fallback
)
SELECT m.id, m.relevance
FROM matched_poems m
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR m.relevance < sqlc.narg(cursor_score)::float8
    OR (m.relevance = sqlc.narg(cursor_score)::float8 AND m.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY m.relevance DESC, m.id DESC
LIMIT sqlc.arg(page_limit);

-- name: SearchUsers :many
WITH matched_users AS (
    SELECT
        u.id,
        u.username,
        u.display_name,
        u.bio,
        u.primary_language,
        u.selected_languages,
        u.poems_count,
        u.followers_count,
        COALESCE(av.storage_key, '')::text AS avatar_storage_key,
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
            CASE
                WHEN u.username = sqlc.arg(query_norm)::text THEN 4.0
                WHEN u.username LIKE (sqlc.arg(query_prefix)::text || '%') ESCAPE '\' THEN 2.5
                WHEN lower(u.display_name) LIKE (sqlc.arg(query_prefix)::text || '%') ESCAPE '\' THEN 2.0
                ELSE 0.0
            END
            + GREATEST(
                similarity(u.username, sqlc.arg(query_norm)::text),
                similarity(lower(u.display_name), sqlc.arg(query_norm)::text)
            )
        )::float8 AS relevance
    FROM users u
    LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
    WHERE u.status = 'active'
      AND (sqlc.narg(lang_filter)::text IS NULL OR sqlc.narg(lang_filter)::text = ANY(u.selected_languages))
      AND (
          u.username = sqlc.arg(query_norm)::text
          OR u.username LIKE (sqlc.arg(query_prefix)::text || '%') ESCAPE '\'
          OR lower(u.display_name) LIKE (sqlc.arg(query_prefix)::text || '%') ESCAPE '\'
          OR u.username % sqlc.arg(query_norm)::text
          OR lower(u.display_name) % sqlc.arg(query_norm)::text
      )
      AND (
          sqlc.narg(viewer_id)::uuid IS NULL
          OR NOT EXISTS (
              SELECT 1 FROM blocks b
              WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
                 OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
          )
      )
)
SELECT
    m.id,
    m.username,
    m.display_name,
    m.bio,
    m.primary_language,
    m.selected_languages,
    m.poems_count,
    m.followers_count,
    m.avatar_storage_key,
    m.is_following,
    m.relevance
FROM matched_users m
WHERE (
    sqlc.narg(cursor_score)::float8 IS NULL
    OR m.relevance < sqlc.narg(cursor_score)::float8
    OR (m.relevance = sqlc.narg(cursor_score)::float8 AND m.id < sqlc.narg(cursor_id)::uuid)
)
ORDER BY m.relevance DESC, m.id DESC
LIMIT sqlc.arg(page_limit);

-- name: GetDiscoveryPoemsByIDs :many
SELECT
    p.id,
    p.author_id,
    p.title,
    p.content,
    p.language,
    p.secondary_languages,
    p.status,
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
WHERE p.id = ANY(sqlc.arg(poem_ids)::uuid[])
  AND p.status = 'published'
  AND p.is_hidden = FALSE
  AND u.status = 'active'
  AND NOT EXISTS (
      SELECT 1 FROM blocks b
      WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND b.blocker_id = sqlc.narg(viewer_id)::uuid
        AND b.blocked_id = p.author_id
  )
  AND NOT EXISTS (
      SELECT 1 FROM blocks b
      WHERE sqlc.narg(viewer_id)::uuid IS NOT NULL
        AND b.blocker_id = p.author_id
        AND b.blocked_id = sqlc.narg(viewer_id)::uuid
  );

-- name: GetDiscoveryUsersByIDs :many
SELECT
    u.id,
    u.username,
    u.display_name,
    COALESCE(av.storage_key, '')::text AS avatar_storage_key
FROM users u
LEFT JOIN media_assets av ON av.id = u.avatar_media_id AND av.status = 'active'
WHERE u.id = ANY(sqlc.arg(user_ids)::uuid[])
  AND u.status = 'active'
  AND (
      sqlc.narg(viewer_id)::uuid IS NULL
      OR NOT EXISTS (
          SELECT 1 FROM blocks b
          WHERE (b.blocker_id = sqlc.narg(viewer_id)::uuid AND b.blocked_id = u.id)
             OR (b.blocker_id = u.id AND b.blocked_id = sqlc.narg(viewer_id)::uuid)
      )
  );
