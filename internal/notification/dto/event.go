package dto

import (
	"time"

	"github.com/google/uuid"
)

type EventPayload interface {
	EventType() string
}

type EventInput struct {
	ID         uuid.UUID
	Source     string
	OccurredAt time.Time
	Payload    EventPayload
}
