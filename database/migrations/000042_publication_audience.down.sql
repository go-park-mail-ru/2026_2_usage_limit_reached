DROP INDEX notification_event_pending_audience_idx;
ALTER TABLE notification_event
    DROP COLUMN audience_cleanup_retry_at,
    DROP COLUMN audience_cleanup_failure_count;
DROP TABLE post_publication_audience;
ALTER TABLE content_event_outbox DROP COLUMN audience_completed_at;
