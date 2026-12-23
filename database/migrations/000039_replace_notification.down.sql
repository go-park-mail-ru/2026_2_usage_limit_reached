DROP TABLE post_like_notification_fact;
DROP TABLE notification;

CREATE TABLE notification (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL,
    event_kind        TEXT NOT NULL,
    post_id           UUID,
    comment_id        UUID,
    comment_like_id   UUID,
    post_like_id      UUID,
    subscription_id   UUID,
    donation_id       UUID,
    scheduled_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at           TIMESTAMPTZ,
    read_at           TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    
    CONSTRAINT fk_notification_user
        FOREIGN KEY (user_id)
        REFERENCES "user" (id)
        ON DELETE RESTRICT,
    CONSTRAINT fk_notification_post
        FOREIGN KEY (post_id)
        REFERENCES post (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notification_comment
        FOREIGN KEY (comment_id)
        REFERENCES comment (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notification_comment_like
        FOREIGN KEY (comment_like_id)
        REFERENCES comment_like (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notification_post_like
        FOREIGN KEY (post_like_id)
        REFERENCES post_like (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notification_sub
        FOREIGN KEY (subscription_id)
        REFERENCES subscription (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notification_donation
        FOREIGN KEY (donation_id)
        REFERENCES donation (payment_order_id)
        ON DELETE CASCADE,
    CONSTRAINT chk_notification_event_kind
        CHECK (event_kind IN (
            'post_published', 'comment_created', 'comment_liked',
            'post_liked', 'subscription_changed', 'donation_received'
        )),
    CONSTRAINT chk_notification_source_kind
        CHECK (
            num_nonnulls(
                post_id, comment_id, comment_like_id,
                post_like_id, subscription_id, donation_id
            ) = 1
            AND (
                (event_kind = 'post_published' AND post_id IS NOT NULL)
                OR (event_kind = 'comment_created' AND comment_id IS NOT NULL)
                OR (event_kind = 'comment_liked' AND comment_like_id IS NOT NULL)
                OR (event_kind = 'post_liked' AND post_like_id IS NOT NULL)
                OR (event_kind = 'subscription_changed' AND subscription_id IS NOT NULL)
                OR (event_kind = 'donation_received' AND donation_id IS NOT NULL)
            )
        ),
    CONSTRAINT chk_notification_read_after_sent
        CHECK (read_at IS NULL OR (sent_at IS NOT NULL AND read_at >= sent_at))
);

CREATE INDEX notification_user_id_idx ON notification (user_id);
CREATE INDEX notification_post_id_idx ON notification (post_id);
CREATE INDEX notification_comment_id_idx ON notification (comment_id);
CREATE INDEX notification_comment_like_id_idx ON notification (comment_like_id);
CREATE INDEX notification_post_like_id_idx ON notification (post_like_id);
CREATE INDEX notification_subscription_id_idx ON notification (subscription_id);
CREATE INDEX notification_donation_id_idx ON notification (donation_id);

CREATE TRIGGER trg_notification_set_updated_at
    BEFORE UPDATE ON notification
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();
