package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	listNotificationsQuery = `
		SELECT n.id, n.type, n.created_at, n.read_at, COALESCE(n.like_actor_id, e.actor_id), e.post_id,
		       e.comment_id, e.tier_name, e.amount_minor, e.currency, e.is_anonymous, COALESCE(n.likes_count, 1)
		FROM notification n
		JOIN notification_event e ON e.event_id = n.event_id
		WHERE n.recipient_id = @recipient_id
		  AND (@types::text[] IS NULL OR n.type = ANY(@types))
		  AND (@unread_only::boolean = false OR n.read_at IS NULL)
		  AND (@cursor_time::timestamptz IS NULL OR (n.created_at, n.id) < (@cursor_time, @cursor_id::uuid))
		ORDER BY n.created_at DESC, n.id DESC
		LIMIT @limit`

	markNotificationReadQuery = `
		UPDATE notification
		SET read_at = statement_timestamp()
		WHERE id = $1 AND recipient_id = $2 AND read_at IS NULL
		RETURNING read_at`

	selectNotificationReadAtQuery = `
		SELECT read_at
		FROM notification
		WHERE id = $1 AND recipient_id = $2`

	markAllNotificationsReadQuery = `
		UPDATE notification
		SET read_at = statement_timestamp()
		WHERE recipient_id = $1
		  AND read_at IS NULL
		  AND ($2::text[] IS NULL OR type = ANY($2))`

	countUnreadQuery = `
		SELECT count(*)
		FROM notification
		WHERE recipient_id = $1
		  AND read_at IS NULL
		  AND ($2::text[] IS NULL OR type = ANY($2))`
)

func (r *Repository) ListNotifications(ctx context.Context, req dto.FeedRequest, types []string, limit int) ([]*dto.FeedItem, int64, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "list notifications"),
		slog.String("recipient_id", req.RecipientID.String()),
	)

	var (
		items []*dto.FeedItem
		count int64
	)

	txOptions := pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	}

	err := pgx.BeginTxFunc(ctx, r.pool, txOptions, func(tx pgx.Tx) error {
		var txErr error

		count, txErr = countUnread(ctx, tx, req.RecipientID, types)
		if txErr != nil {
			return txErr
		}

		var cursorTime any
		var cursorID any

		if req.Cursor != nil {
			cursorTime = req.Cursor.CreatedAt
			cursorID = req.Cursor.ID
		}

		isUnreadOnly := req.Status == "unread"

		rows, queryErr := tx.Query(
			ctx,
			listNotificationsQuery,
			pgx.NamedArgs{
				"recipient_id": req.RecipientID,
				"types":        types,
				"unread_only":  isUnreadOnly,
				"cursor_time":  cursorTime,
				"cursor_id":    cursorID,
				"limit":        limit,
			},
		)
		if queryErr != nil {
			return fmt.Errorf("query notifications: %w", queryErr)
		}
		defer rows.Close()

		items = make([]*dto.FeedItem, 0, limit)

		for rows.Next() {
			item := &dto.FeedItem{}

			scanErr := rows.Scan(
				&item.ID,
				&item.Type,
				&item.CreatedAt,
				&item.ReadAt,
				&item.ActorID,
				&item.PostID,
				&item.CommentID,
				&item.TierName,
				&item.AmountMinor,
				&item.Currency,
				&item.IsAnonymous,
				&item.LikesCount,
			)
			if scanErr != nil {
				return fmt.Errorf("scan notification: %w", scanErr)
			}

			items = append(items, item)
		}

		if rowsErr := rows.Err(); rowsErr != nil {
			return fmt.Errorf("read notifications: %w", rowsErr)
		}

		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list notification snapshot: %w", err)
	}

	return items, count, nil
}

func (r *Repository) MarkRead(ctx context.Context, recipientID, notificationID uuid.UUID, types []string) (*models.MarkReadResult, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "mark notification read"),
		slog.String("recipient_id", recipientID.String()),
	)

	result := &models.MarkReadResult{}
	txOptions := pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

	err := pgx.BeginTxFunc(ctx, r.pool, txOptions, func(tx pgx.Tx) error {
		if err := lockFeed(ctx, tx, recipientID); err != nil {
			return err
		}

		err := tx.QueryRow(
			ctx,
			markNotificationReadQuery,
			notificationID,
			recipientID,
		).Scan(&result.ReadAt)

		if errors.Is(err, pgx.ErrNoRows) {
			var readAt *time.Time

			err = tx.QueryRow(
				ctx,
				selectNotificationReadAtQuery,
				notificationID,
				recipientID,
			).Scan(&readAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrNotificationNotFound
			}
			if err != nil {
				return fmt.Errorf("get read time: %w", err)
			}
			if readAt == nil {
				return errors.New("notification has no read time after update")
			}

			result.ReadAt = *readAt
		} else if err != nil {
			return fmt.Errorf("mark notification read: %w", err)
		} else {
			result.Changed = true
		}

		result.UnreadCount, err = countUnread(ctx, tx, recipientID, types)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("mark notification read transaction: %w", err)
	}

	return result, nil
}

func (r *Repository) MarkAllRead(ctx context.Context, recipientID uuid.UUID, types []string) (*models.MarkAllReadResult, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "mark all notifications read"),
		slog.String("recipient_id", recipientID.String()),
	)

	result := &models.MarkAllReadResult{}
	txOptions := pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

	err := pgx.BeginTxFunc(ctx, r.pool, txOptions, func(tx pgx.Tx) error {
		if err := lockFeed(ctx, tx, recipientID); err != nil {
			return err
		}

		tag, err := tx.Exec(ctx, markAllNotificationsReadQuery, recipientID, types)
		if err != nil {
			return fmt.Errorf("mark notifications read: %w", err)
		}

		result.MarkedCount = tag.RowsAffected()
		result.UnreadCount, err = countUnread(ctx, tx, recipientID, types)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("mark notifications read transaction: %w", err)
	}

	return result, nil
}

func countUnread(ctx context.Context, db settingsQuerier, recipientID uuid.UUID, types []string) (int64, error) {
	var count int64

	if err := db.QueryRow(ctx, countUnreadQuery, recipientID, types).Scan(&count); err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}

	return count, nil
}

func (r *Repository) CountUnread(ctx context.Context, recipientID uuid.UUID, types []string) (int64, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "count unread notifications"),
		slog.String("recipient_id", recipientID.String()),
	)

	return countUnread(ctx, r.pool, recipientID, types)
}
