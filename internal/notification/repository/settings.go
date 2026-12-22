package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type settingsQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func getSettings(ctx context.Context, db settingsQuerier, recipientID uuid.UUID) (*models.Settings, error) {
	const query = `SELECT new_posts_enabled, new_posts_scope, comments_enabled,
		comments_on_my_posts, comments_replies_to_me, likes_on_my_posts,
		likes_on_my_comments, new_subscribers_enabled, donations_enabled
		FROM notification_settings WHERE recipient_id = $1`

	settings := models.DefaultSettings()
	var scope string
	err := db.QueryRow(ctx, query, recipientID).Scan(
		&settings.NewPostsEnabled,
		&scope,
		&settings.CommentsEnabled,
		&settings.CommentsOnMyPosts,
		&settings.CommentsRepliesToMe,
		&settings.LikesOnMyPosts,
		&settings.LikesOnMyComments,
		&settings.NewSubscribersEnabled,
		&settings.DonationsEnabled,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return settings, nil
	}

	if err != nil {
		return nil, fmt.Errorf("get notification settings for %s: %w", recipientID, err)
	}

	settings.NewPostsScope = models.NewPostsScope(scope)
	return settings, nil
}

func (r *Repository) GetSettings(ctx context.Context, recipientID uuid.UUID) (*models.Settings, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get notification settings"),
		slog.String("recipient_id", recipientID.String()),
	)

	return getSettings(ctx, r.pool, recipientID)
}

func (r *Repository) SaveSettings(ctx context.Context, recipientID uuid.UUID, settings *models.Settings) error {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "save notification settings"),
		slog.String("recipient_id", recipientID.String()),
	)

	const query = `INSERT INTO notification_settings (
		recipient_id, new_posts_enabled, new_posts_scope, comments_enabled,
		comments_on_my_posts, comments_replies_to_me, likes_on_my_posts,
		likes_on_my_comments, new_subscribers_enabled, donations_enabled
	) VALUES (@recipient_id, @new_posts_enabled, @new_posts_scope, @comments_enabled,
		@comments_on_my_posts, @comments_replies_to_me, @likes_on_my_posts,
		@likes_on_my_comments, @new_subscribers_enabled, @donations_enabled)
	ON CONFLICT (recipient_id) DO UPDATE SET
		new_posts_enabled = EXCLUDED.new_posts_enabled,
		new_posts_scope = EXCLUDED.new_posts_scope,
		comments_enabled = EXCLUDED.comments_enabled,
		comments_on_my_posts = EXCLUDED.comments_on_my_posts,
		comments_replies_to_me = EXCLUDED.comments_replies_to_me,
		likes_on_my_posts = EXCLUDED.likes_on_my_posts,
		likes_on_my_comments = EXCLUDED.likes_on_my_comments,
		new_subscribers_enabled = EXCLUDED.new_subscribers_enabled,
		donations_enabled = EXCLUDED.donations_enabled`
		
	_, err := r.pool.Exec(ctx, query, pgx.NamedArgs{
		"recipient_id":            recipientID,
		"new_posts_enabled":       settings.NewPostsEnabled,
		"new_posts_scope":         string(settings.NewPostsScope),
		"comments_enabled":        settings.CommentsEnabled,
		"comments_on_my_posts":    settings.CommentsOnMyPosts,
		"comments_replies_to_me":  settings.CommentsRepliesToMe,
		"likes_on_my_posts":       settings.LikesOnMyPosts,
		"likes_on_my_comments":    settings.LikesOnMyComments,
		"new_subscribers_enabled": settings.NewSubscribersEnabled,
		"donations_enabled":       settings.DonationsEnabled,
	})
	if err != nil {
		return fmt.Errorf("save notification settings for %s: %w", recipientID, err)
	}

	return nil
}
