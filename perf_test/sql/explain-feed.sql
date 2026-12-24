-- Запрос первой страницы гостя. Параметры подставлены константами; generic plan может отличаться.
EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)
WITH page AS (
    SELECT p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count,
           p.cover_media_id,
           NOT (COALESCE(p.author_id = NULL::uuid, false)
             OR COALESCE(active_stage.subscription_type_id, pa.subscription_type_id) IS NULL
             OR COALESCE(COALESCE(active_stage.subscription_type_id, pa.subscription_type_id) = ANY('{}'::uuid[]), false)) AS locked
    FROM post p
    LEFT JOIN post_access pa ON pa.post_id = p.id
    LEFT JOIN LATERAL (
        SELECT pas.subscription_type_id
        FROM post_access_stage pas
        WHERE pas.post_id = p.id AND pas.starts_at <= now()
        ORDER BY pas.starts_at DESC
        LIMIT 1
    ) active_stage ON TRUE
    WHERE p.status = 'published'
      AND (p.publication_ends_at IS NULL OR p.publication_ends_at > statement_timestamp())
      AND (NULL::timestamptz IS NULL OR (p.published_at, p.id) < (NULL::timestamptz, NULL::uuid))
\if :search
      AND (p.title ILIKE :'pattern' OR (
          (COALESCE(p.author_id = NULL::uuid, false)
           OR COALESCE(active_stage.subscription_type_id, pa.subscription_type_id) IS NULL
           OR COALESCE(COALESCE(active_stage.subscription_type_id, pa.subscription_type_id) = ANY('{}'::uuid[]), false))
          AND p.search_text ILIKE :'pattern'))
\endif
    ORDER BY p.published_at DESC, p.id DESC
    LIMIT 21
)
SELECT p.id, p.author_id, p.title,
       CASE WHEN p.locked THEN '' ELSE p.body END AS body_preview,
       p.published_at, p.likes_count, p.locked,
       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = NULL::uuid) AS liked_by_me,
       p.cover_media_id,
       (SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
FROM page p
ORDER BY p.published_at DESC, p.id DESC;
