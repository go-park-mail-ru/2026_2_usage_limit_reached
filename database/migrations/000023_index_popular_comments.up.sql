CREATE INDEX comments_roots_popular_idx
    ON comments (post_id, (CASE WHEN deleted_at IS NULL THEN likes_count ELSE 0 END) DESC, created_at DESC, id DESC)
    WHERE parent_id IS NULL;

CREATE INDEX comments_replies_popular_idx
    ON comments (post_id, parent_id, (CASE WHEN deleted_at IS NULL THEN likes_count ELSE 0 END) DESC, created_at DESC, id DESC)
    WHERE parent_id IS NOT NULL;
