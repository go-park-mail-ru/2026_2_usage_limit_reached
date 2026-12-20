package content

import (
	"errors"

	"github.com/google/uuid"
)

const (
	CommentCreatedType = "comment_created"
	CommentRepliedType = "comment_replied"
	PostLikedType      = "post_liked"
)

var (
	ErrUnavailable     = errors.New("content service unavailable")
	ErrInvalidRequest  = errors.New("invalid content request")
	ErrInvalidResponse = errors.New("invalid content response")
)

type CommentCreated struct {
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	PostAuthorID    uuid.UUID `json:"post_author_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
}

type CommentReplied struct {
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
	ParentAuthorID  uuid.UUID `json:"parent_author_id"`
}

type PostLiked struct {
	PostID       uuid.UUID `json:"post_id"`
	PostAuthorID uuid.UUID `json:"post_author_id"`
	LikerID      uuid.UUID `json:"liker_id"`
}

type NotificationPost struct {
	ID               uuid.UUID
	Title            string
	Locked           bool
	RequiredTierName *string
}

func (CommentCreated) EventType() string { return CommentCreatedType }

func (CommentReplied) EventType() string { return CommentRepliedType }

func (PostLiked) EventType() string { return PostLikedType }
