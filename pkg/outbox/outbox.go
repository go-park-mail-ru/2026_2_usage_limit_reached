package outbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type EventToEnqueue struct {
	Type       string
	OccurredAt time.Time
	Payload    any
}

type Writer struct {
	insertSQL string
}

func NewWriter(table string) *Writer {
	return &Writer{
		insertSQL: "INSERT INTO " + pgx.Identifier{table}.Sanitize() +
			" (event_id, type, occurred_at, payload) VALUES ($1, $2, $3, $4)",
	}
}

func (w *Writer) Enqueue(ctx context.Context, tx pgx.Tx, event EventToEnqueue) (uuid.UUID, error) {
	if event.OccurredAt.IsZero() {
		return uuid.Nil, fmt.Errorf("outbox: occurred_at is required")
	}

	body, err := json.Marshal(event.Payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: encode payload: %w", err)
	}
	if !bytes.HasPrefix(body, []byte("{")) {
		return uuid.Nil, fmt.Errorf("outbox: payload must be a JSON object")
	}

	id, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: generate event ID: %w", err)
	}

	_, err = tx.Exec(ctx, w.insertSQL, id, event.Type, event.OccurredAt.UTC(), json.RawMessage(body))
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: insert event: %w", err)
	}

	return id, nil
}
