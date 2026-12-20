package dto

import (
	"time"

	"github.com/google/uuid"
)

type EventInput struct {
	ID           uuid.UUID
	Source       string
	Type         string
	OccurredAt   time.Time
	PostID       uuid.UUID
	CommentID    *uuid.UUID
	PostAuthorID uuid.UUID
	ActorID      uuid.UUID
}
