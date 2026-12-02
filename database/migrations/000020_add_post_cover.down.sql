DROP INDEX IF EXISTS post_cover_media_id_idx;

ALTER TABLE post DROP CONSTRAINT IF EXISTS fk_post_cover_media;

ALTER TABLE post DROP COLUMN IF EXISTS cover_media_id;
