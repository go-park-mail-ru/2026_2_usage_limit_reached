DROP TABLE notification;

CREATE TABLE notification (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id     UUID NOT NULL,
    recipient_id UUID NOT NULL,
    type         TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL,
    read_at      TIMESTAMPTZ,
    UNIQUE (recipient_id, event_id),
    FOREIGN KEY (event_id, type, created_at)
        REFERENCES notification_event (event_id, type, occurred_at)
);

CREATE INDEX notification_recipient_created_idx
    ON notification (recipient_id, created_at DESC, id DESC);

CREATE INDEX notification_recipient_unread_idx
    ON notification (recipient_id, created_at DESC, id DESC)
    WHERE read_at IS NULL;

CREATE TABLE post_like_notification_fact (
    post_id UUID NOT NULL REFERENCES post (id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    like_id UUID,
    PRIMARY KEY (post_id, user_id)
);
