CREATE TABLE notification_event (
    event_id                  UUID PRIMARY KEY,
    type                      TEXT NOT NULL,
    occurred_at               TIMESTAMPTZ NOT NULL,
    processed_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    audience_cleanup_pending  BOOLEAN NOT NULL DEFAULT false,
    actor_id                  UUID,
    is_anonymous              BOOLEAN NOT NULL DEFAULT false,
    post_id                   UUID,
    comment_id                UUID,
    tier_name                 TEXT,
    amount_minor              BIGINT,
    currency                  TEXT,
    UNIQUE (event_id, type, occurred_at),
    CHECK (type IN (
        'post_published', 'comment_created', 'comment_replied', 'post_liked',
        'comment_liked', 'subscriber_joined', 'donation_received'
    )),
    CHECK (NOT audience_cleanup_pending OR type = 'post_published'),
    CHECK (NOT is_anonymous OR type = 'donation_received'),
    CHECK ((actor_id IS NULL) = is_anonymous),
    CHECK ((post_id IS NOT NULL) = (type IN (
        'post_published', 'comment_created', 'comment_replied', 'post_liked', 'comment_liked'
    ))),
    CHECK ((comment_id IS NOT NULL) = (type IN ('comment_created', 'comment_replied', 'comment_liked'))),
    CHECK ((tier_name IS NOT NULL) = (type = 'subscriber_joined')),
    CHECK (tier_name IS NULL OR length(btrim(tier_name)) > 0),
    CHECK ((amount_minor IS NOT NULL) = (type = 'donation_received')),
    CHECK (amount_minor IS NULL OR amount_minor > 0),
    CHECK ((currency IS NOT NULL) = (type = 'donation_received')),
    CHECK (currency IS NULL OR currency ~ '^[A-Z]{3}$')
);

CREATE TABLE notification_settings (
    recipient_id           UUID PRIMARY KEY,
    new_posts_enabled      BOOLEAN NOT NULL DEFAULT true,
    new_posts_scope        TEXT NOT NULL DEFAULT 'accessible' CHECK (new_posts_scope IN ('accessible', 'all')),
    comments_enabled       BOOLEAN NOT NULL DEFAULT true,
    comments_on_my_posts   BOOLEAN NOT NULL DEFAULT true,
    comments_replies_to_me BOOLEAN NOT NULL DEFAULT true,
    likes_on_my_posts      BOOLEAN NOT NULL DEFAULT true,
    likes_on_my_comments   BOOLEAN NOT NULL DEFAULT true,
    new_subscribers_enabled BOOLEAN NOT NULL DEFAULT true,
    donations_enabled      BOOLEAN NOT NULL DEFAULT true
);
