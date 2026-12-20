package content

import "github.com/google/uuid"

const (
	CommentCreatedType = "comment_created"
	PostLikedType      = "post_liked"
)

type CommentCreated struct {
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	PostAuthorID    uuid.UUID `json:"post_author_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
}

type PostLiked struct {
	PostID       uuid.UUID `json:"post_id"`
	PostAuthorID uuid.UUID `json:"post_author_id"`
	LikerID      uuid.UUID `json:"liker_id"`
}
