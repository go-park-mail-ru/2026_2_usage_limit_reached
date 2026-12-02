-- Обложка поста, ссылка на таблицу media, независима от вложений в body
ALTER TABLE post ADD COLUMN cover_media_id UUID;

ALTER TABLE post
    ADD CONSTRAINT fk_post_cover_media
        FOREIGN KEY (cover_media_id)
        REFERENCES media (id)
        ON DELETE SET NULL;

CREATE INDEX post_cover_media_id_idx ON post (cover_media_id);
