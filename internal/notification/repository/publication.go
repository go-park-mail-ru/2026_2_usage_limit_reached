package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const publicationOperationTimeout = 5 * time.Second

func (r *Repository) PublicationProgress(ctx context.Context, eventID uuid.UUID) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, publicationOperationTimeout)
	defer cancel()

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "read publication progress"),
		slog.String("event_id", eventID.String()),
	)
	const query = `
		SELECT COALESCE(publication_cursor::text, ''), publication_completed
		FROM notification_event
		WHERE event_id = $1 AND type = 'post_published'`

	var cursor string
	var completed bool
	err := r.pool.QueryRow(ctx, query, eventID).Scan(&cursor, &completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read publication progress: %w", err)
	}
	return cursor, completed, nil
}

func (r eventTx) SavePublicationPage(ctx context.Context, event models.NotificationEvent, cursor, next string, recipients []publication.AudienceRecipient) ([]uuid.UUID, bool, error) {
	const register = `
		INSERT INTO notification_event (event_id, type, occurred_at, actor_id, post_id)
		VALUES (@event_id, @type, @occurred_at, @actor_id, @post_id)
		ON CONFLICT (event_id) DO NOTHING`
	_, err := r.tx.Exec(ctx, register, pgx.NamedArgs{
		"event_id": event.ID, "type": event.Type, "occurred_at": event.OccurredAt,
		"actor_id": event.ActorID, "post_id": event.PostID,
	})
	if err != nil {
		return nil, false, fmt.Errorf("register publication event: %w", err)
	}

	const lockProgress = `
		SELECT COALESCE(publication_cursor::text, ''), publication_completed
		FROM notification_event
		WHERE event_id = $1 AND type = 'post_published'
		FOR UPDATE`

	var (
		current string
		completed bool
	)
	err = r.tx.QueryRow(ctx, lockProgress, event.ID).Scan(&current, &completed)
	if err != nil {
		return nil, false, fmt.Errorf("lock publication progress: %w", err)
	}
	if completed || current != cursor {
		return nil, false, nil
	}

	delivered, err := insertPublicationPage(ctx, r.tx, event, recipients)
	if err != nil {
		return nil, false, err
	}

	const updateProgress = `
		UPDATE notification_event
		SET publication_cursor = NULLIF(@next_cursor, '')::uuid,
		    publication_completed = @completed,
		    audience_cleanup_pending = @completed
		WHERE event_id = @event_id`
	_, err = r.tx.Exec(ctx, updateProgress, pgx.NamedArgs{
		"event_id": event.ID, "next_cursor": next, "completed": next == "",
	})
	if err != nil {
		return nil, false, fmt.Errorf("save publication progress: %w", err)
	}
	return delivered, true, nil
}

func insertPublicationPage(ctx context.Context, tx pgx.Tx, event models.NotificationEvent, recipients []publication.AudienceRecipient) ([]uuid.UUID, error) {
	const deliver = `
			INSERT INTO notification (event_id, recipient_id, type, created_at)
			SELECT @event_id, audience.recipient_id, @type, @occurred_at
			FROM unnest(@recipient_ids::uuid[], @accessible::boolean[]) AS audience(recipient_id, accessible)
			LEFT JOIN notification_settings settings ON settings.recipient_id = audience.recipient_id
			WHERE audience.recipient_id <> @actor_id
			  AND COALESCE(settings.new_posts_enabled, @default_enabled)
			  AND (audience.accessible OR COALESCE(settings.new_posts_scope, @default_scope) = 'all')
			RETURNING recipient_id`

	if len(recipients) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(recipients))
	accessible := make([]bool, 0, len(recipients))
	for _, recipient := range recipients {
		ids = append(ids, recipient.RecipientID)
		accessible = append(accessible, recipient.AccessibleAtPublication)
	}
	defaults := models.DefaultSettings()
	rows, err := tx.Query(ctx, deliver, pgx.NamedArgs{
		"event_id": event.ID, "type": event.Type, "occurred_at": event.OccurredAt,
		"recipient_ids": ids, "accessible": accessible, "actor_id": event.ActorID,
		"default_enabled": defaults.NewPostsEnabled, "default_scope": string(defaults.NewPostsScope),
	})
	if err != nil {
		return nil, fmt.Errorf("save publication notifications: %w", err)
	}
	delivered, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("read publication recipients: %w", err)
	}
	return delivered, nil
}

func (r *Repository) PendingPublicationCleanup(ctx context.Context, limit int) ([]models.PublicationCleanup, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "list pending publication cleanups"),
	)

	const query = `
		SELECT event_id, audience_cleanup_failure_count FROM notification_event
		WHERE audience_cleanup_pending AND audience_cleanup_retry_at <= now()
		ORDER BY audience_cleanup_retry_at, event_id
		LIMIT $1`

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending publication cleanups: %w", err)
	}

	ids, err := pgx.CollectRows(rows, pgx.RowToStructByPos[models.PublicationCleanup])
	if err != nil {
		return nil, fmt.Errorf("read pending publication cleanups: %w", err)
	}

	return ids, nil
}

func (r *Repository) CompletePublicationCleanup(ctx context.Context, eventID uuid.UUID) error {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "complete publication cleanup"),
		slog.String("event_id", eventID.String()),
	)

	const query = `UPDATE notification_event SET audience_cleanup_pending = false WHERE event_id = $1 AND audience_cleanup_pending`
	if _, err := r.pool.Exec(ctx, query, eventID); err != nil {
		return fmt.Errorf("complete publication cleanup for %s: %w", eventID, err)
	}

	return nil
}

func (r *Repository) RetryPublicationCleanup(ctx context.Context, eventID uuid.UUID, delay time.Duration) error {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "retry publication cleanup"),
		slog.String("event_id", eventID.String()),
	)

	const query = `
		UPDATE notification_event
		SET audience_cleanup_retry_at = now() + make_interval(secs => $2),
		    audience_cleanup_failure_count = LEAST(audience_cleanup_failure_count::bigint + 1, 2147483647)::integer
		WHERE event_id = $1 AND audience_cleanup_pending`
	if _, err := r.pool.Exec(ctx, query, eventID, delay.Seconds()); err != nil {
		return fmt.Errorf("schedule publication cleanup retry for %s: %w", eventID, err)
	}

	return nil
}
