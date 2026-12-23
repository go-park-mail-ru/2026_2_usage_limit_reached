ALTER TABLE notification_event
    ADD COLUMN publication_cursor UUID,
    ADD COLUMN publication_completed BOOLEAN NOT NULL DEFAULT false;

UPDATE notification_event SET publication_completed = true WHERE type = 'post_published';
