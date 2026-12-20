package outbox_worker

import (
	"context"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Repository struct {
	pool  postgres.DB
	table string
}

func NewOutboxRepository(pool postgres.DB, table string) *Repository {
	return &Repository{pool: pool, table: pgx.Identifier{table}.Sanitize()}
}

func (r *Repository) ListPending(ctx context.Context, limit int) ([]PendingEvent, error) {
	query := `
		SELECT event_id, type, occurred_at, payload
		FROM ` + r.table + `
		WHERE published_at IS NULL AND next_attempt_at <= now()
		ORDER BY next_attempt_at, event_id
		LIMIT $1`

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending events: %w", err)
	}
	defer rows.Close()

	events := make([]PendingEvent, 0)
	for rows.Next() {
		var event PendingEvent
		if err := rows.Scan(&event.EventID, &event.Type, &event.OccurredAt, &event.Payload); err != nil {
			return nil, fmt.Errorf("scan pending event: %w", err)
		}

		events = append(events, event)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pending events: %w", err)
	}

	return events, nil
}

func (r *Repository) MarkPublished(ctx context.Context, eventID uuid.UUID) error {
	query := `
		UPDATE ` + r.table + `
		SET published_at = now()
		WHERE event_id = $1 AND published_at IS NULL`

	_, err := r.pool.Exec(ctx, query, eventID)
	if err != nil {
		return fmt.Errorf("mark %s published: %w", eventID, err)
	}

	return nil
}

func (r *Repository) ScheduleRetry(ctx context.Context, eventID uuid.UUID, delay time.Duration) error {
	query := `
		UPDATE ` + r.table + `
		SET next_attempt_at = now() + make_interval(secs => $2)
		WHERE event_id = $1 AND published_at IS NULL`

	_, err := r.pool.Exec(ctx, query, eventID, delay.Seconds())
	if err != nil {
		return fmt.Errorf("schedule retry for %s: %w", eventID, err)
	}

	return nil
}
