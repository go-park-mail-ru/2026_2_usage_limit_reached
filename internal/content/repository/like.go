package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type likeEvent interface {
	EventType() string
}

func (r *Repository) enqueueLikeEvent(ctx context.Context, tx pgx.Tx, occurredAt time.Time, payload likeEvent) error {
	_, err := r.outbox.Enqueue(ctx, tx, outbox.EventToEnqueue{
		Type: payload.EventType(), OccurredAt: occurredAt, Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("enqueue %s: %w", payload.EventType(), err)
	}

	return nil
}

func deleteNotifiedLike(ctx context.Context, tx pgx.Tx, query string, targetID, userID uuid.UUID) (uuid.UUID, time.Time, error) {
	var (
		likeID     uuid.UUID
		occurredAt time.Time
	)
	err := tx.QueryRow(ctx, query, targetID, userID).Scan(&likeID, &occurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, time.Time{}, nil
	}

	if err != nil {
		return uuid.Nil, time.Time{}, fmt.Errorf("delete reaction: %w", err)
	}

	return likeID, occurredAt, nil
}

func (r *Repository) ListLikes(ctx context.Context, target dto.LikeTarget, access models.CommentPostAccess, cursor *dto.LikeCursor, limit int) ([]dto.LikeRow, error) {
	const checkComment = `
		SELECT 1 FROM comments WHERE id = $1 AND post_id = $2 AND deleted_at IS NULL`
	const postLikes = `
		SELECT id, user_id, created_at FROM post_like
		WHERE post_id = $1 AND ($2::timestamptz IS NULL OR (created_at, id) < ($2, $3::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $4`
	const commentLikes = `
		SELECT id, user_id, created_at FROM comment_likes
		WHERE comment_id = $1 AND ($2::timestamptz IS NULL OR (created_at, id) < ($2, $3::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $4`

	var (
		cursorTime *time.Time
		cursorID   *uuid.UUID
	)
	if cursor != nil {
		cursorTime, cursorID = &cursor.CreatedAt, &cursor.ID
	}

	var likes []dto.LikeRow
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.pool, opts, func(tx pgx.Tx) error {
		if err := checkCommentPostAccess(ctx, tx, target.PostID, access); err != nil {
			return err
		}

		query, targetID := postLikes, target.PostID
		if target.CommentID != uuid.Nil {
			var found int
			err := tx.QueryRow(ctx, checkComment, target.CommentID, target.PostID).Scan(&found)
			if err != nil {
				return mapCommentQueryError(err, "get comment for likes", models.ErrCommentNotFound)
			}
			query, targetID = commentLikes, target.CommentID
		}

		rows, err := tx.Query(ctx, query, targetID, cursorTime, cursorID, limit)
		if err != nil {
			return fmt.Errorf("query likes: %w", err)
		}
		likes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[dto.LikeRow])
		if err != nil {
			return fmt.Errorf("read likes: %w", err)
		}
		return nil
	})

	return likes, err
}
