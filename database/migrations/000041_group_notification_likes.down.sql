DROP TABLE notification_like_contribution;
DROP INDEX notification_open_comment_likes_idx;
DROP INDEX notification_open_post_likes_idx;
ALTER TABLE notification
    DROP CONSTRAINT notification_like_group_check,
    DROP COLUMN likes_count,
    DROP COLUMN like_actor_id,
    DROP COLUMN like_comment_id,
    DROP COLUMN like_post_id;
DROP INDEX comment_likes_page_idx;
DROP INDEX post_like_page_idx;
ALTER TABLE comment_likes DROP COLUMN created_at, DROP COLUMN id;
DROP TABLE comment_like_notification_fact;
