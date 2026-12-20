CREATE TABLE author_post ( -- таблица для учета постов без донатов или подписок, созданных через них
    post_id UUID PRIMARY KEY,
    author_id UUID NOT NULL
);

INSERT INTO author_post (post_id, author_id)
SELECT id, author_id
FROM post
WHERE published_at IS NOT NULL;

CREATE INDEX idx_author_post_author_id_post_id ON author_post (author_id, post_id DESC);
