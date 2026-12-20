package dto

import (
	"time"

	"github.com/google/uuid"
)

type LikeTarget struct {
	PostID    uuid.UUID `json:"post_id"`
	CommentID uuid.UUID `json:"comment_id"`
}

type LikeCursor struct {
	Target    LikeTarget `json:"target"`
	CreatedAt time.Time  `json:"created_at"`
	ID        uuid.UUID  `json:"id"`
}

type LikeRow struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	CreatedAt time.Time
}

type Liker struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	Nickname  string    `json:"nickname"`
	AvatarURL *string   `json:"avatar_url"`
}

type LikesPage struct {
	Items []Liker
	Next  *LikeCursor
}

type LikesResponse struct {
	Items      []Liker `json:"items"`
	NextCursor *string `json:"next_cursor"`
}
