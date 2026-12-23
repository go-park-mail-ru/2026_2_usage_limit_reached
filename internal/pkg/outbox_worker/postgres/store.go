package outbox_worker

import (
	"context"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type OutboxStore struct {
	pool  postgres.DB
	table string
}

func NewOutboxStore(pool postgres.DB, table string) *OutboxStore {
	return &OutboxStore{pool: pool, table: pgx.Identifier{table}.Sanitize()}
}

func (r *OutboxStore) ListPending(ctx context.Context, limit int) ([]PendingEvent, error) {
	query := `
		SELECT event_id, type, occurred_at, payload, attempt_count
		FROM ` + r.table + `
		WHERE published_at IS NULL AND failed_at IS NULL AND next_attempt_at <= now()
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
		if err := rows.Scan(&event.EventID, &event.Type, &event.OccurredAt, &event.Payload, &event.AttemptCount); err != nil {
			return nil, fmt.Errorf("scan pending event: %w", err)
		}

		events = append(events, event)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read pending events: %w", err)
	}

	return events, nil
}

func (r *OutboxStore) MarkPublished(ctx context.Context, eventID uuid.UUID) error {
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

func (r *OutboxStore) ScheduleRetry(ctx context.Context, eventID uuid.UUID, delay time.Duration, cause error) error {
	query := `
		UPDATE ` + r.table + `
		SET next_attempt_at = now() + make_interval(secs => $2),
		    attempt_count = attempt_count + 1,
		    last_error = $3
		WHERE event_id = $1 AND published_at IS NULL AND failed_at IS NULL`

	_, err := r.pool.Exec(ctx, query, eventID, delay.Seconds(), cause.Error())
	if err != nil {
		return fmt.Errorf("schedule retry for %s: %w", eventID, err)
	}

	return nil
}

func (r *OutboxStore) MarkFailed(ctx context.Context, eventID uuid.UUID, cause error) error {
	query := `
		UPDATE ` + r.table + `
		SET failed_at = now(), attempt_count = attempt_count + 1, last_error = $2
		WHERE event_id = $1 AND published_at IS NULL AND failed_at IS NULL`

	_, err := r.pool.Exec(ctx, query, eventID, cause.Error())
	if err != nil {
		return fmt.Errorf("mark %s failed: %w", eventID, err)
	}
	return nil
}
