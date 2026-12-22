CREATE TABLE content_event_outbox (
    event_id         UUID PRIMARY KEY,
    type             TEXT NOT NULL CHECK (type ~ '^[a-z][a-z0-9_]*$'),
    occurred_at      TIMESTAMPTZ NOT NULL,
    payload          JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at     TIMESTAMPTZ,
    next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempt_count    INTEGER NOT NULL DEFAULT 0,
    last_error       TEXT,
    failed_at        TIMESTAMPTZ
);

CREATE TABLE monetization_event_outbox (
    LIKE content_event_outbox INCLUDING ALL 
);

CREATE INDEX content_event_outbox_pending_idx
    ON content_event_outbox (next_attempt_at, event_id)
    WHERE published_at IS NULL AND failed_at IS NULL;
CREATE INDEX monetization_event_outbox_pending_idx
    ON monetization_event_outbox (next_attempt_at, event_id)
    WHERE published_at IS NULL AND failed_at IS NULL;
