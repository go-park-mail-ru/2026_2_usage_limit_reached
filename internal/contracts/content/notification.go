package content

import (
	"errors"

	"github.com/google/uuid"
)

const PublicationAudiencePageSize = 1000

const (
	PostPublishedType  = "post_published"
	CommentCreatedType = "comment_created"
	CommentRepliedType = "comment_replied"
	PostLikedType      = "post_liked"
	CommentLikedType   = "comment_liked"
	PostUnlikedType    = "post_unliked"
	CommentUnlikedType = "comment_unliked"
)

var (
	ErrAudienceNotFound = errors.New("publication audience not found")
	ErrUnavailable      = errors.New("content service unavailable")
	ErrInvalidRequest   = errors.New("invalid content request")
	ErrInvalidResponse  = errors.New("invalid content response")
)

//easyjson:json
type CommentCreated struct {
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	PostAuthorID    uuid.UUID `json:"post_author_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
}

//easyjson:json
type CommentReplied struct {
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
	ParentAuthorID  uuid.UUID `json:"parent_author_id"`
}

//easyjson:json
type PostLiked struct {
	LikeID       uuid.UUID `json:"like_id"`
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

//easyjson:json
type CommentLiked struct {
	LikeID          uuid.UUID `json:"like_id"`
	PostID          uuid.UUID `json:"post_id"`
	CommentID       uuid.UUID `json:"comment_id"`
	CommentAuthorID uuid.UUID `json:"comment_author_id"`
	LikerID         uuid.UUID `json:"liker_id"`
}

//easyjson:json
type PostUnliked PostLiked

//easyjson:json
type CommentUnliked CommentLiked

func (CommentLiked) EventType() string   { return CommentLikedType }
func (PostUnliked) EventType() string    { return PostUnlikedType }
func (CommentUnliked) EventType() string { return CommentUnlikedType }

//easyjson:json
type PostPublished struct {
	PostID   uuid.UUID `json:"post_id"`
	AuthorID uuid.UUID `json:"author_id"`
}

func (PostPublished) EventType() string { return PostPublishedType }
