package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Repository struct {
	pool   postgres.DB
	logger *slog.Logger
}

func NewRepository(db *postgres.DBClient, logger *slog.Logger) *Repository {
	return &Repository{pool: db.Pool, logger: logger}
}

func (r *Repository) WithinTx(ctx context.Context, fn func(usecase.EventTx) error) error {
	r.logger.DebugContext(ctx, "executing transaction", slog.String("op", "process notification event"))

	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(eventTx{tx: tx})
	})
}

type eventTx struct {
	tx pgx.Tx
}

func (r eventTx) InsertEventIfNew(ctx context.Context, event models.NotificationEvent) (bool, error) {
	const query = `
		INSERT INTO notification_event (event_id, type, occurred_at, actor_id, post_id, comment_id, tier_name, is_anonymous, amount_minor, currency)
		VALUES (@event_id, @type, @occurred_at, @actor_id, @post_id, @comment_id, @tier_name, @is_anonymous, @amount_minor, @currency)
		ON CONFLICT (event_id) DO NOTHING
		RETURNING event_id`

	var id uuid.UUID
	err := r.tx.QueryRow(ctx, query, pgx.NamedArgs{
		"event_id": event.ID, "type": event.Type, "occurred_at": event.OccurredAt,
		"actor_id": event.ActorID, "post_id": event.PostID, "comment_id": event.CommentID,
		"tier_name": event.TierName, "is_anonymous": event.IsAnonymous,
		"amount_minor": event.AmountMinor, "currency": event.Currency,
	}).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert notification event %s: %w", event.ID, err)
	}

	return true, nil
}

func (r eventTx) GetSettings(ctx context.Context, recipientID uuid.UUID) (*models.Settings, error) {
	return getSettings(ctx, r.tx, recipientID)
}

func (r eventTx) InsertNotification(ctx context.Context, event models.NotificationEvent) error {
	const query = `
		INSERT INTO notification (event_id, recipient_id, type, created_at)
		VALUES ($1, $2, $3, $4)`
	_, err := r.tx.Exec(ctx, query, event.ID, event.RecipientID, event.Type, event.OccurredAt)
	if err != nil {
		return fmt.Errorf("insert notification for event %s: %w", event.ID, err)
	}

	return nil
}
