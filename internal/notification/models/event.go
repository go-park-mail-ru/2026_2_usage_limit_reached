package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrInvalidEvent = errors.New("invalid notification event")

type NotificationEvent struct {
	ID          uuid.UUID
	Type        string
	OccurredAt  time.Time
	ActorID     *uuid.UUID
	PostID      *uuid.UUID
	CommentID   *uuid.UUID
	RecipientID uuid.UUID
	TierName    *string
	IsAnonymous bool
	AmountMinor *int64
	Currency    *string
}

type NewPostsScope string

const (
	NewPostsScopeAccessible NewPostsScope = "accessible"
	NewPostsScopeAll        NewPostsScope = "all"
)

type Settings struct {
	NewPostsEnabled       bool
	NewPostsScope         NewPostsScope
	CommentsEnabled       bool
	CommentsOnMyPosts     bool
	CommentsRepliesToMe   bool
	LikesOnMyPosts        bool
	LikesOnMyComments     bool
	NewSubscribersEnabled bool
	DonationsEnabled      bool
}

func DefaultSettings() *Settings {
	return &Settings{
		NewPostsEnabled:       true,
		NewPostsScope:         NewPostsScopeAccessible,
		CommentsEnabled:       true,
		CommentsOnMyPosts:     true,
		CommentsRepliesToMe:   true,
		LikesOnMyPosts:        true,
		LikesOnMyComments:     true,
		NewSubscribersEnabled: true,
		DonationsEnabled:      true,
	}
}

type PublicationCleanup struct {
	EventID      uuid.UUID
	FailureCount int
}
