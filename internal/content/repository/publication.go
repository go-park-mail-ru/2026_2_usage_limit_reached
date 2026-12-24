package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type postTx struct {
	tx     pgx.Tx
	logger *slog.Logger
	outbox *outbox.Writer
}

func (r *Repository) WithinPostTx(ctx context.Context, fn func(usecase.PostTx) error) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(postTx{tx: tx, logger: r.logger, outbox: r.outbox})
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == "post_access_stage_before_publication_end" {
		return models.ErrInvalidAccessSchedule
	}

	return err
}

func (r postTx) LockFirstPublication(ctx context.Context, postID, authorID uuid.UUID) (bool, error) {
	const query = `
		SELECT published_at IS NULL
		FROM post
		WHERE id = $1 AND author_id = $2
		FOR NO KEY UPDATE`

	var firstPublication bool
	err := r.tx.QueryRow(ctx, query, postID, authorID).Scan(&firstPublication)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, models.ErrPostNotFound
	}
	if err != nil {
		return false, fmt.Errorf("lock post publication: %w", err)
	}

	return firstPublication, nil
}

func (r postTx) StartPublication(ctx context.Context, postID, authorID uuid.UUID) (*models.Publication, error) {
	query := `
		SELECT p.published_at, ` + activeTierExpr + `
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT starts_at, subscription_type_id
			FROM post_access_stage
			WHERE post_id = p.id AND starts_at <= p.published_at
			ORDER BY starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE p.id = $1`

	var post models.Publication
	if err := r.tx.QueryRow(ctx, query, postID).Scan(&post.PublishedAt, &post.RequiredTierID); err != nil {
		return nil, fmt.Errorf("read publication time and access: %w", err)
	}

	eventID, err := r.outbox.Enqueue(ctx, r.tx, outbox.EventToEnqueue{
		Type:       contentcontract.PostPublishedType,
		OccurredAt: post.PublishedAt,
		Payload:    contentcontract.PostPublished{PostID: postID, AuthorID: authorID},
	})
	if err != nil {
		return nil, fmt.Errorf("enqueue publication: %w", err)
	}

	post.EventID = eventID
	return &post, nil
}

func (r postTx) SavePublicationRecipients(ctx context.Context, eventID uuid.UUID, recipients []publication.AudienceRecipient) error {
	columns := []string{"event_id", "recipient_id", "accessible_at_publication"}
	rows := pgx.CopyFromSlice(len(recipients), func(i int) ([]any, error) {
		return []any{eventID, recipients[i].RecipientID, recipients[i].AccessibleAtPublication}, nil
	})

	_, err := r.tx.CopyFrom(ctx, pgx.Identifier{"post_publication_audience"}, columns, rows)
	if err != nil {
		return fmt.Errorf("save publication recipients: %w", err)
	}

	return nil
}

func (r *Repository) GetPublicationAudience(ctx context.Context, eventID uuid.UUID, after *uuid.UUID, limit int) ([]publication.AudienceRecipient, error) {
	const (
		ready = `
			SELECT audience_completed_at IS NULL
			FROM content_event_outbox
			WHERE event_id = $1 AND type = 'post_published'`
		page = `
			SELECT recipient_id, accessible_at_publication
			FROM post_publication_audience
			WHERE event_id = $1 AND ($2::uuid IS NULL OR recipient_id > $2)
			ORDER BY recipient_id
			LIMIT $3`
	)

	var recipients []publication.AudienceRecipient
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var available bool
		err := tx.QueryRow(ctx, ready, eventID).Scan(&available)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !available) {
			return contentcontract.ErrAudienceNotFound
		}
		if err != nil {
			return err
		}

		rows, err := tx.Query(ctx, page, eventID, after, limit)
		if err != nil {
			return err
		}
		recipients, err = pgx.CollectRows(rows, pgx.RowToStructByPos[publication.AudienceRecipient])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("get publication audience: %w", err)
	}

	return recipients, nil
}

func (r *Repository) CompletePublicationAudience(ctx context.Context, eventID uuid.UUID) error {
	const (
		complete = `
			UPDATE content_event_outbox
			SET audience_completed_at = COALESCE(audience_completed_at, statement_timestamp())
			WHERE event_id = $1 AND type = 'post_published'`
		remove = `DELETE FROM post_publication_audience WHERE event_id = $1`
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, complete, eventID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return contentcontract.ErrAudienceNotFound
		}
		_, err = tx.Exec(ctx, remove, eventID)
		return err
	})
	if err != nil {
		return fmt.Errorf("complete publication audience: %w", err)
	}

	return nil
}
