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
	ActorID     uuid.UUID
	PostID      uuid.UUID
	CommentID   *uuid.UUID
	RecipientID uuid.UUID
}

type Settings struct {
	CommentsEnabled   bool
	CommentsOnMyPosts bool
	LikesOnMyPosts    bool
}

func DefaultSettings() Settings {
	return Settings{CommentsEnabled: true, CommentsOnMyPosts: true, LikesOnMyPosts: true}
}
