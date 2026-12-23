package dto

import (
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

//easyjson:json
type CreateCommentRequest struct {
	Text     string     `json:"text"`
	ParentID *uuid.UUID `json:"parent_id"`
}

//easyjson:json
type UpdateCommentRequest struct {
	Text          string    `json:"text"`
	LastUpdatedAt time.Time `json:"last_updated_at"`
}

//easyjson:json
type CommentResponse struct {
	ID        uuid.UUID  `json:"id"`
	PostID    uuid.UUID  `json:"post_id"`
	UserID    uuid.UUID  `json:"user_id"`
	ParentID  *uuid.UUID `json:"parent_id"`
	Text      string     `json:"text"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

//easyjson:json
type TimedCommentsCursor struct {
	PostID    uuid.UUID `json:"post_id"`
	Sort      string    `json:"sort"`
	CreatedAt time.Time `json:"created_at"`
	ID        uuid.UUID `json:"id"`
}

//easyjson:json
type PopularCommentsCursor struct {
	PostID     uuid.UUID `json:"post_id"`
	Sort       string    `json:"sort"`
	CreatedAt  time.Time `json:"created_at"`
	ID         uuid.UUID `json:"id"`
	LikesCount *int64    `json:"likes_count"`
}

//easyjson:json
type CommentBranchCursor struct {
	PostID uuid.UUID `json:"post_id"`
	RootID uuid.UUID `json:"root_id"`
	Sort   string    `json:"sort"`
	Path   string    `json:"path"`
}

//easyjson:json
type CommentItem struct {
	ID                 uuid.UUID       `json:"id"`
	PostID             uuid.UUID       `json:"post_id"`
	ParentID           *uuid.UUID      `json:"parent_id"`
	Text               string          `json:"text"`
	Author             *AuthorResponse `json:"author"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	LikesCount         int64           `json:"likes_count"`
	LikedByMe          bool            `json:"liked_by_me"`
	HasReplies         bool            `json:"has_replies"`
	Deleted            bool            `json:"deleted"`
	RepliesCount       int64           `json:"replies_count"`
	ThreadRepliesCount *int64          `json:"thread_replies_count,omitempty"`
	CanEdit            bool            `json:"can_edit"`
	CanDelete          bool            `json:"can_delete"`
}

//easyjson:json
type CommentsPageResponse struct {
	Items      []CommentItem `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

//easyjson:json
type RootCommentsPageResponse struct {
	CommentsPageResponse
	TotalCount int64 `json:"total_count"`
}

type CommentPage[Cursor any] struct {
	feed.Page[CommentItem, Cursor]
	TotalCount *int64
}

//easyjson:json
type CommentContextResponse struct {
	Root               CommentItem   `json:"root"`
	Ancestors          []CommentItem `json:"ancestors"`
	Comment            CommentItem   `json:"comment"`
	Depth              int           `json:"depth"`
	ReplyTo            *CommentItem  `json:"reply_to"`
	AncestorsTruncated bool          `json:"ancestors_truncated"`
}

//easyjson:json
type CommentLikeResponse struct {
	LikesCount int64 `json:"likes_count"`
	LikedByMe  bool  `json:"liked_by_me"`
}

type CommentContextParams struct {
	PostID         uuid.UUID
	CommentID      uuid.UUID
	ViewerID       *uuid.UUID
	AncestorsLimit int
}

type CommentListParams struct {
	ViewerID *uuid.UUID
	PostID   uuid.UUID
	ParentID *uuid.UUID
	Sort     string
	Limit    int
}

func ToCommentResponse(comment *models.Comment) *CommentResponse {
	return &CommentResponse{
		ID:        comment.ID,
		PostID:    comment.PostID,
		UserID:    comment.UserID,
		ParentID:  comment.ParentID,
		Text:      comment.Text,
		CreatedAt: comment.CreatedAt,
		UpdatedAt: comment.UpdatedAt,
	}
}

func ToCommentItem(comment *models.CommentListItem, author *AuthorResponse) CommentItem {
	return CommentItem{
		ID:                 comment.ID,
		PostID:             comment.PostID,
		ParentID:           comment.ParentID,
		Text:               comment.Text,
		Author:             author,
		CreatedAt:          comment.CreatedAt,
		UpdatedAt:          comment.UpdatedAt,
		LikesCount:         comment.LikesCount,
		LikedByMe:          comment.LikedByMe,
		HasReplies:         comment.RepliesCount > 0,
		Deleted:            comment.Deleted,
		RepliesCount:       comment.RepliesCount,
		ThreadRepliesCount: comment.ThreadRepliesCount,
	}
}
