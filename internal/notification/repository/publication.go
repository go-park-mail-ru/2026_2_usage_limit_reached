package repository

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) PublicationProcessed(ctx context.Context, eventID uuid.UUID) (bool, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "check processed publication"),
		slog.String("event_id", eventID.String()),
	)

	const query = `
		SELECT EXISTS (
			SELECT 1 FROM notification_event WHERE event_id = $1 AND type = 'post_published'
		)`

	var processed bool
	err := r.pool.QueryRow(ctx, query, eventID).Scan(&processed)
	if err != nil {
		return false, fmt.Errorf("check processed publication: %w", err)
	}

	return processed, nil
}

func (r eventTx) InsertPublication(ctx context.Context, event models.NotificationEvent, recipients []publication.AudienceRecipient) ([]uuid.UUID, error) {
	const (
		register = `
			INSERT INTO notification_event (event_id, type, occurred_at, actor_id, post_id, audience_cleanup_pending)
			VALUES ($1, $2, $3, $4, $5, true)
			ON CONFLICT (event_id) DO NOTHING`
		deliver = `
			INSERT INTO notification (event_id, recipient_id, type, created_at)
			SELECT $1, audience.recipient_id, $2, $3
			FROM unnest($4::uuid[], $5::boolean[]) AS audience(recipient_id, accessible)
			LEFT JOIN notification_settings settings ON settings.recipient_id = audience.recipient_id
			WHERE audience.recipient_id <> $6
			  AND COALESCE(settings.new_posts_enabled, $7)
			  AND (audience.accessible OR COALESCE(settings.new_posts_scope, $8) = 'all')
			RETURNING recipient_id`
	)

	ids := make([]uuid.UUID, 0, len(recipients))
	accessible := make([]bool, 0, len(recipients))
	for _, recipient := range recipients {
		ids = append(ids, recipient.RecipientID)
		accessible = append(accessible, recipient.AccessibleAtPublication)
	}

	tag, err := r.tx.Exec(ctx, register, event.ID, event.Type, event.OccurredAt, event.ActorID, event.PostID)
	if err != nil {
		return nil, fmt.Errorf("register publication event: %w", err)
	}
	if tag.RowsAffected() == 0 || len(ids) == 0 {
		return nil, nil
	}

	defaults := models.DefaultSettings()
	rows, err := r.tx.Query(ctx, deliver, event.ID, event.Type, event.OccurredAt, ids, accessible, event.ActorID,
		defaults.NewPostsEnabled, string(defaults.NewPostsScope))
	if err != nil {
		return nil, fmt.Errorf("save publication notifications: %w", err)
	}

	delivered, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("read publication recipients: %w", err)
	}
	return delivered, nil
}

func (r *Repository) PendingPublicationCleanup(ctx context.Context, limit int) ([]uuid.UUID, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "list pending publication cleanups"),
	)

	const query = `
		SELECT event_id FROM notification_event
		WHERE audience_cleanup_pending AND audience_cleanup_retry_at <= now()
		ORDER BY audience_cleanup_retry_at, event_id
		LIMIT $1`

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query pending publication cleanups: %w", err)
	}

	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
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

func (r *Repository) RetryPublicationCleanup(ctx context.Context, eventID uuid.UUID) error {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "retry publication cleanup"),
		slog.String("event_id", eventID.String()),
	)

	const query = `
		UPDATE notification_event SET audience_cleanup_retry_at = now() + interval '10 seconds'
		WHERE event_id = $1 AND audience_cleanup_pending`
	if _, err := r.pool.Exec(ctx, query, eventID); err != nil {
		return fmt.Errorf("schedule publication cleanup retry for %s: %w", eventID, err)
	}

	return nil
}
