ALTER TABLE content_event_outbox ADD COLUMN audience_completed_at TIMESTAMPTZ;

CREATE TABLE post_publication_audience (
    event_id UUID NOT NULL REFERENCES content_event_outbox (event_id),
    recipient_id UUID NOT NULL,
    accessible_at_publication BOOLEAN NOT NULL,
    PRIMARY KEY (event_id, recipient_id)
);

ALTER TABLE notification_event
    ADD COLUMN audience_cleanup_retry_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN audience_cleanup_failure_count INTEGER NOT NULL DEFAULT 0 CHECK (audience_cleanup_failure_count >= 0);

CREATE INDEX notification_event_pending_audience_idx
    ON notification_event (audience_cleanup_retry_at, event_id)
    WHERE audience_cleanup_pending;
