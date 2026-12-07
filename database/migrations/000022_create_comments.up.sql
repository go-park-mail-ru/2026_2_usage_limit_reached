CREATE TABLE comments (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id     UUID NOT NULL REFERENCES post (id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES "user" (id) ON DELETE RESTRICT,
    parent_id   UUID,
    text        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    likes_count BIGINT NOT NULL DEFAULT 0 CHECK (likes_count >= 0),

    CONSTRAINT comments_id_post_unique UNIQUE (id, post_id),
    CONSTRAINT comments_parent_same_post_fk
        FOREIGN KEY (parent_id, post_id) REFERENCES comments (id, post_id),
    CONSTRAINT comments_no_self_reply CHECK (parent_id <> id),
    CONSTRAINT chk_comments_text_not_blank CHECK (length(trim(text)) > 0)
);

CREATE INDEX comments_roots_cursor_idx
    ON comments (post_id, created_at DESC, id DESC)
    WHERE parent_id IS NULL;

CREATE INDEX comments_replies_cursor_idx
    ON comments (post_id, parent_id, created_at, id)
    WHERE parent_id IS NOT NULL;

CREATE TRIGGER trg_comments_set_updated_at
    BEFORE UPDATE OF text, deleted_at ON comments
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

CREATE TABLE comment_likes (
    comment_id UUID NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    PRIMARY KEY (comment_id, user_id)
);

CREATE INDEX comment_likes_user_id_idx ON comment_likes (user_id);

CREATE FUNCTION update_comment_likes_count()
RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        UPDATE comments SET likes_count = likes_count + 1 WHERE id = NEW.comment_id;
        RETURN NEW;
    END IF;

    UPDATE comments SET likes_count = likes_count - 1 WHERE id = OLD.comment_id;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_comment_like_insert
    AFTER INSERT ON comment_likes
    FOR EACH ROW
    EXECUTE FUNCTION update_comment_likes_count();

CREATE TRIGGER trg_comment_like_delete
    AFTER DELETE ON comment_likes
    FOR EACH ROW
    EXECUTE FUNCTION update_comment_likes_count();
