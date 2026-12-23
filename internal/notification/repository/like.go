package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func lockFeed(ctx context.Context, tx pgx.Tx, recipientID uuid.UUID) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('notification.feed:' || $1::uuid::text, 0))", recipientID); err != nil {
		return fmt.Errorf("lock notification feed: %w", err)
	}
	return nil
}

func (r eventTx) LockFeed(ctx context.Context, recipientID uuid.UUID) error {
	return lockFeed(ctx, r.tx, recipientID)
}

const insertLikeContribution = `
	INSERT INTO notification_like_contribution (
		target_type, like_id, recipient_id, actor_id, post_id, comment_id, liked_at, state
	)
	VALUES (@target_type, @like_id, @recipient_id, @actor_id, @post_id, @comment_id, @liked_at, @state)
	ON CONFLICT (target_type, like_id) DO NOTHING`

func likeContributionArgs(like models.LikeContribution, likedAt any, state string) pgx.NamedArgs {
	return pgx.NamedArgs{
		"target_type": like.TargetType(), "like_id": like.LikeID, "recipient_id": like.RecipientID,
		"actor_id": like.ActorID, "post_id": like.PostID, "comment_id": like.CommentID,
		"liked_at": likedAt, "state": state,
	}
}

func (r eventTx) ApplyLike(ctx context.Context, event models.NotificationEvent, like models.LikeContribution, enabled bool) (bool, error) {
	tag, err := r.tx.Exec(ctx, insertLikeContribution, likeContributionArgs(like, event.OccurredAt, "ignored"))
	if err != nil {
		return false, fmt.Errorf("register like contribution: %w", err)
	}
	if tag.RowsAffected() == 0 {
		_, err := r.likeGroup(ctx, like)
		return false, err
	}
	if !enabled {
		return false, nil
	}

	groupID, created, err := r.openLikeGroup(ctx, event, like)
	if err != nil {
		return false, err
	}

	const attach = `
		UPDATE notification_like_contribution
		SET state = 'included', notification_id = $3
		WHERE target_type = $1 AND like_id = $2`
	if _, err := r.tx.Exec(ctx, attach, like.TargetType(), like.LikeID, groupID); err != nil {
		return false, fmt.Errorf("attach like contribution: %w", err)
	}
	if created {
		return true, nil
	}

	_, err = r.updateLikeGroup(ctx, groupID, 1)
	return err == nil, err
}

func (r eventTx) openLikeGroup(ctx context.Context, event models.NotificationEvent, like models.LikeContribution) (uuid.UUID, bool, error) {
	const (
		postGroup = `
		SELECT id FROM notification
		WHERE recipient_id = $1 AND type = 'post_liked' AND like_post_id = $2 AND read_at IS NULL`
		commentGroup = `
		SELECT id FROM notification
		WHERE recipient_id = $1 AND type = 'comment_liked' AND like_comment_id = $2 AND read_at IS NULL`
		insertGroup = `
		INSERT INTO notification
		 (event_id, recipient_id, type, created_at, like_post_id, like_comment_id, like_actor_id, likes_count)
		VALUES (@event_id, @recipient_id, @type, @created_at, @post_id, @comment_id, @actor_id, 1)
		RETURNING id`
	)

	query, targetID := postGroup, like.PostID
	if like.CommentID != nil {
		query, targetID = commentGroup, *like.CommentID
	}

	var groupID uuid.UUID
	err := r.tx.QueryRow(ctx, query, like.RecipientID, targetID).Scan(&groupID)
	if err == nil {
		return groupID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("get open like group: %w", err)
	}

	if err := r.tx.QueryRow(ctx, insertGroup, pgx.NamedArgs{
		"event_id": event.ID, "recipient_id": like.RecipientID, "type": event.Type,
		"created_at": event.OccurredAt, "post_id": like.PostID,
		"comment_id": like.CommentID, "actor_id": like.ActorID,
	}).Scan(&groupID); err != nil {
		return uuid.Nil, false, fmt.Errorf("create like group: %w", err)
	}
	return groupID, true, nil
}

func (r eventTx) likeGroup(ctx context.Context, like models.LikeContribution) (*uuid.UUID, error) {
	const query = `
		SELECT notification_id
		FROM notification_like_contribution
		WHERE target_type = @target_type AND like_id = @like_id AND recipient_id = @recipient_id
		  AND actor_id = @actor_id AND post_id = @post_id AND comment_id IS NOT DISTINCT FROM @comment_id::uuid`

	var groupID *uuid.UUID
	err := r.tx.QueryRow(ctx, query, pgx.NamedArgs{
		"target_type": like.TargetType(), "like_id": like.LikeID, "recipient_id": like.RecipientID,
		"actor_id": like.ActorID, "post_id": like.PostID, "comment_id": like.CommentID,
	}).Scan(&groupID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: inconsistent like contribution", models.ErrInvalidEvent)
	}
	if err != nil {
		return nil, fmt.Errorf("get like contribution: %w", err)
	}
	return groupID, nil
}

func (r eventTx) RemoveLike(ctx context.Context, like models.LikeContribution) (bool, error) {
	tag, err := r.tx.Exec(ctx, insertLikeContribution, likeContributionArgs(like, nil, "removed"))
	if err != nil {
		return false, fmt.Errorf("register like removal: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return false, nil
	}

	groupID, err := r.likeGroup(ctx, like)
	if err != nil {
		return false, err
	}

	const detach = `
		UPDATE notification_like_contribution SET state = 'removed', notification_id = NULL
		WHERE target_type = $1 AND like_id = $2 AND state <> 'removed'`
	if _, err := r.tx.Exec(ctx, detach, like.TargetType(), like.LikeID); err != nil {
		return false, fmt.Errorf("remove like contribution: %w", err)
	}
	if groupID == nil {
		return false, nil
	}

	const deleteEmpty = `DELETE FROM notification WHERE id = $1 AND read_at IS NULL AND likes_count = 1`
	deleted, err := r.tx.Exec(ctx, deleteEmpty, *groupID)
	if err != nil {
		return false, fmt.Errorf("delete empty like group: %w", err)
	}
	if deleted.RowsAffected() > 0 {
		return true, nil
	}

	return r.updateLikeGroup(ctx, *groupID, -1)
}

func (r eventTx) updateLikeGroup(ctx context.Context, groupID uuid.UUID, delta int) (bool, error) {
	const query = `
		UPDATE notification n
		SET likes_count = n.likes_count + $2,
		    like_actor_id = (
		        SELECT actor_id
		        FROM notification_like_contribution
		        WHERE notification_id = n.id AND state = 'included'
		        ORDER BY liked_at DESC, like_id DESC
		        LIMIT 1
		    )
		WHERE n.id = $1 AND n.read_at IS NULL`
	tag, err := r.tx.Exec(ctx, query, groupID, delta)
	if err != nil {
		return false, fmt.Errorf("update like group: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
