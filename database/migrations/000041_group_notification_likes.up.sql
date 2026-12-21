CREATE TABLE comment_like_notification_fact (
    comment_id UUID NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    like_id UUID NOT NULL,
    PRIMARY KEY (comment_id, user_id)
);

ALTER TABLE comment_likes
    ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT 'epoch';
ALTER TABLE comment_likes ALTER COLUMN created_at SET DEFAULT statement_timestamp();

CREATE INDEX post_like_page_idx ON post_like (post_id, created_at DESC, id DESC);
CREATE INDEX comment_likes_page_idx ON comment_likes (comment_id, created_at DESC, id DESC);

ALTER TABLE notification
    ADD COLUMN like_post_id UUID,
    ADD COLUMN like_comment_id UUID,
    ADD COLUMN like_actor_id UUID,
    ADD COLUMN likes_count INTEGER,
    ADD CONSTRAINT notification_like_group_check CHECK (
        (likes_count IS NULL AND like_post_id IS NULL AND like_comment_id IS NULL AND like_actor_id IS NULL)
        OR (likes_count IS NOT NULL AND likes_count > 0 AND like_post_id IS NOT NULL AND like_actor_id IS NOT NULL
            AND ((type = 'post_liked' AND like_comment_id IS NULL)
                OR (type = 'comment_liked' AND like_comment_id IS NOT NULL)))
    );

CREATE UNIQUE INDEX notification_open_post_likes_idx ON notification (recipient_id, like_post_id)
    WHERE read_at IS NULL AND type = 'post_liked' AND like_post_id IS NOT NULL;
CREATE UNIQUE INDEX notification_open_comment_likes_idx ON notification (recipient_id, like_comment_id)
    WHERE read_at IS NULL AND type = 'comment_liked' AND like_comment_id IS NOT NULL;

CREATE TABLE notification_like_contribution (
    target_type TEXT NOT NULL,
    like_id UUID NOT NULL,
    recipient_id UUID NOT NULL,
    actor_id UUID NOT NULL,
    post_id UUID NOT NULL,
    comment_id UUID,
    liked_at TIMESTAMPTZ,
    notification_id UUID REFERENCES notification (id),
    state TEXT NOT NULL,
    PRIMARY KEY (target_type, like_id),
    CHECK ((target_type = 'post' AND comment_id IS NULL) OR (target_type = 'comment' AND comment_id IS NOT NULL)),
    CHECK (state IN ('included', 'ignored', 'removed')),
    CHECK ((state = 'included') = (notification_id IS NOT NULL)),
    CHECK (state = 'removed' OR liked_at IS NOT NULL)
);

CREATE INDEX notification_like_contribution_group_idx
    ON notification_like_contribution (notification_id, liked_at DESC, like_id DESC)
    WHERE state = 'included';
