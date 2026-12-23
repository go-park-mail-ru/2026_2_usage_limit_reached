package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrCommentNotFound      = errors.New("comment not found")
	ErrCommentConflict      = errors.New("comment was updated or deleted")
	ErrCommentAccessChanged = errors.New("post access changed")
	ErrCommentParentMissing = errors.New("comment parent not found")
	ErrCommentParentDeleted = errors.New("comment parent is deleted")
)

type CommentPostAccess struct {
	AuthorID       uuid.UUID
	RequiredTierID *uuid.UUID
}

type Comment struct {
	ID        uuid.UUID
	PostID    uuid.UUID
	UserID    uuid.UUID
	ParentID  *uuid.UUID
	Text      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type CommentListItem struct {
	Comment
	LikesCount         int64
	LikedByMe          bool
	RepliesCount       int64
	ThreadRepliesCount *int64
	BranchPath         string
	Deleted            bool
}

type CommentContext struct {
	Items []*CommentListItem
	Depth int
}

type CommentList struct {
	Items      []*CommentListItem
	TotalCount *int64
}

func (a CommentPostAccess) Equal(other CommentPostAccess) bool {
	if a.AuthorID != other.AuthorID {
		return false
	}
	if a.RequiredTierID == nil || other.RequiredTierID == nil {
		return a.RequiredTierID == nil && other.RequiredTierID == nil
	}

	return *a.RequiredTierID == *other.RequiredTierID
}
