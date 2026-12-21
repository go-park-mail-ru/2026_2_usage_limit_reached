CREATE TABLE subscriber_profile (
    user_id UUID PRIMARY KEY,
    username TEXT NOT NULL,
    nickname TEXT NOT NULL
);

INSERT INTO subscriber_profile (user_id, username, nickname)
SELECT u.id, u.username, u.nickname
FROM "user" u
WHERE EXISTS (SELECT 1 FROM subscription s WHERE s.user_id = u.id);

CREATE INDEX subscriber_profile_username_trgm_idx ON subscriber_profile USING gin (username gin_trgm_ops);
CREATE INDEX subscriber_profile_nickname_trgm_idx ON subscriber_profile USING gin (nickname gin_trgm_ops);
