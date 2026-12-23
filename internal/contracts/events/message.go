package events

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

//easyjson:json
type Message struct {
	EventID    uuid.UUID       `json:"event_id"`
	Source     string          `json:"source"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
}
