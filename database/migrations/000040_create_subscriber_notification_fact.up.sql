CREATE TABLE subscriber_notification_fact (
    reader_id UUID NOT NULL,
    author_id UUID NOT NULL,
    PRIMARY KEY (reader_id, author_id)
);
