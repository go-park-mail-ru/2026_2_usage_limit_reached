package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) CreatePostView(ctx context.Context, userID, postID uuid.UUID) error {
	const getPostAuthor = `SELECT author_id FROM post WHERE id = $1 AND status = 'published'`

	var authorID uuid.UUID
	if err := r.pool.QueryRow(ctx, getPostAuthor, postID).Scan(&authorID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPostNotFound
		}
		return fmt.Errorf("get post author: %w", err)
	}

	if authorID == userID {
		return nil
	}

	const insertPostView = `
		INSERT INTO post_view (post_id, user_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING
	`

	if _, err := r.pool.Exec(ctx, insertPostView, postID, userID); err != nil {
		return fmt.Errorf("insert post view: %w", err)
	}

	return nil
}
