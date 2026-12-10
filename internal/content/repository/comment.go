package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const commentPostAccessQuery = `
		SELECT p.author_id, CASE WHEN stage.starts_at IS NOT NULL THEN stage.subscription_type_id
		            ELSE pa.subscription_type_id END
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT starts_at, subscription_type_id
			FROM post_access_stage
			WHERE post_id = p.id AND starts_at <= statement_timestamp()
			ORDER BY starts_at DESC
			LIMIT 1
		) stage ON TRUE
		WHERE p.id = $1 AND p.status = 'published' AND ` + livePostExpr

func (r *Repository) GetCommentPostAccess(ctx context.Context, postID uuid.UUID) (*models.CommentPostAccess, error) {
	var access models.CommentPostAccess
	err := r.pool.QueryRow(ctx, commentPostAccessQuery, postID).Scan(&access.AuthorID, &access.RequiredTierID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, models.ErrPostNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("get comment post access: %w", err)
	}

	return &access, nil
}

func (r *Repository) CreateComment(ctx context.Context, comment models.Comment, access models.CommentPostAccess) (*models.Comment, error) {
	const lockParent = `
		SELECT deleted_at IS NOT NULL FROM comments
		WHERE id = $1 AND post_id = $2 FOR SHARE`

	const insertComment = `
		INSERT INTO comments (post_id, user_id, parent_id, text)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at`

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, comment.PostID, access); err != nil {
			return err
		}

		if comment.ParentID != nil {
			var deleted bool
			err := tx.QueryRow(ctx, lockParent, *comment.ParentID, comment.PostID).Scan(&deleted)
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrCommentParentMissing
			}

			if err != nil {
				return fmt.Errorf("lock comment parent: %w", err)
			}

			if deleted {
				return models.ErrCommentParentDeleted
			}
		}

		if err := tx.QueryRow(ctx, insertComment, comment.PostID, comment.UserID, comment.ParentID, comment.Text).
			Scan(&comment.ID, &comment.CreatedAt, &comment.UpdatedAt); err != nil {
			return fmt.Errorf("insert comment: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &comment, nil
}

func (r *Repository) GetNewComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) ([]*models.CommentListItem, error) {
	const cursorConditionAndOrder = `AND ($2::timestamptz IS NULL OR (c.created_at, c.id) < ($2, $3::uuid))
		ORDER BY c.created_at DESC, c.id DESC`

	return r.getTimedComments(ctx, params, cursor, cursorConditionAndOrder, access)
}

func (r *Repository) GetOldComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) ([]*models.CommentListItem, error) {
	const cursorConditionAndOrder = `AND ($2::timestamptz IS NULL OR (c.created_at, c.id) > ($2, $3::uuid))
		ORDER BY c.created_at ASC, c.id ASC`

	return r.getTimedComments(ctx, params, cursor, cursorConditionAndOrder, access)
}

func (r *Repository) getTimedComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, cursorConditionAndOrder string, access models.CommentPostAccess) ([]*models.CommentListItem, error) {
	var createdAt *time.Time
	var id *uuid.UUID
	if cursor != nil {
		createdAt = &cursor.CreatedAt
		id = &cursor.ID
	}

	args := []any{params.PostID, createdAt, id, params.Limit, params.ViewerID, params.ParentID}
	query := buildCommentsQuery(params.ParentID, cursorConditionAndOrder)

	return r.getComments(ctx, params, query, args, access)
}

func (r *Repository) GetPopularComments(ctx context.Context, params dto.CommentListParams, cursor *dto.PopularCommentsCursor, access models.CommentPostAccess) ([]*models.CommentListItem, error) {
	const cursorConditionAndOrder = `AND ($2::timestamptz IS NULL OR (CASE WHEN c.deleted_at IS NULL THEN c.likes_count ELSE 0 END, c.created_at, c.id)
		< ($7::bigint, $2, $3::uuid))
		ORDER BY visible_likes_count DESC, c.created_at DESC, c.id DESC`

	var createdAt *time.Time
	var id *uuid.UUID
	var likes *int64
	if cursor != nil {
		createdAt = &cursor.CreatedAt
		id = &cursor.ID
		likes = cursor.LikesCount
	}

	args := []any{params.PostID, createdAt, id, params.Limit, params.ViewerID, params.ParentID, likes}
	query := buildCommentsQuery(params.ParentID, cursorConditionAndOrder)

	return r.getComments(ctx, params, query, args, access)
}

func buildCommentsQuery(parentID *uuid.UUID, cursorConditionAndOrder string) string {
	const selectComments = `
		SELECT c.id, c.post_id, c.user_id, c.parent_id,
			CASE WHEN c.deleted_at IS NULL THEN c.text ELSE '' END,
			c.created_at, c.updated_at, c.deleted_at IS NOT NULL,
			CASE WHEN c.deleted_at IS NULL THEN c.likes_count ELSE 0 END AS visible_likes_count,
			c.deleted_at IS NULL AND EXISTS (
				SELECT 1 FROM comment_likes cl WHERE cl.comment_id = c.id AND cl.user_id = $5::uuid
			),
			thread.has_replies
		FROM comments c
		CROSS JOIN LATERAL (
			WITH RECURSIVE descendants AS (
				SELECT child.id, child.deleted_at
				FROM comments child
				WHERE child.post_id = c.post_id AND child.parent_id = c.id
				UNION ALL
				SELECT child.id, child.deleted_at
				FROM descendants d
				JOIN comments child ON child.post_id = c.post_id AND child.parent_id = d.id
				WHERE d.deleted_at IS NOT NULL
			)
			SELECT EXISTS (SELECT 1 FROM descendants WHERE deleted_at IS NULL) AS has_replies
		) thread
		WHERE c.post_id = $1
			AND (c.deleted_at IS NULL OR thread.has_replies)`

	query := selectComments
	if parentID == nil {
		query += ` AND $6::uuid IS NULL AND c.parent_id IS NULL`
	} else {
		query += ` AND c.parent_id = $6::uuid`
	}

	return query + " " + cursorConditionAndOrder + ` LIMIT $4`
}

func (r *Repository) getComments(ctx context.Context, params dto.CommentListParams, query string, args []any, access models.CommentPostAccess) ([]*models.CommentListItem, error) {
	items := make([]*models.CommentListItem, 0)
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var current models.CommentPostAccess
		err := tx.QueryRow(ctx, commentPostAccessQuery, params.PostID).Scan(&current.AuthorID, &current.RequiredTierID)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPostNotFound
		}

		if err != nil {
			return fmt.Errorf("read comment post access: %w", err)
		}

		if !current.Equal(access) {
			return models.ErrCommentAccessChanged
		}

		if params.ParentID != nil {
			var exists bool
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND post_id = $2)`, *params.ParentID, params.PostID).Scan(&exists)

			if err != nil {
				return fmt.Errorf("find comment parent: %w", err)
			}

			if !exists {
				return models.ErrCommentParentMissing
			}
		}

		rows, err := tx.Query(ctx, query, args...)

		if err != nil {
			return fmt.Errorf("query comments: %w", err)
		}

		defer rows.Close()

		for rows.Next() {
			var item models.CommentListItem
			if err := rows.Scan(&item.ID, &item.PostID, &item.UserID, &item.ParentID, &item.Text,
				&item.CreatedAt, &item.UpdatedAt, &item.Deleted, &item.LikesCount, &item.LikedByMe, &item.HasReplies); err != nil {
				return fmt.Errorf("scan comment: %w", err)
			}

			items = append(items, &item)
		}

		return rows.Err()
	})

	if err != nil {
		return nil, err
	}

	return items, nil
}

func lockCommentPostAccess(ctx context.Context, tx pgx.Tx, postID uuid.UUID, access models.CommentPostAccess) error {
	var found int
	err := tx.QueryRow(ctx, `SELECT 1 FROM post WHERE id = $1 FOR SHARE`, postID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrPostNotFound
	}

	if err != nil {
		return fmt.Errorf("lock comment post: %w", err)
	}

	var current models.CommentPostAccess
	err = tx.QueryRow(ctx, commentPostAccessQuery, postID).Scan(&current.AuthorID, &current.RequiredTierID)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrCommentAccessChanged
	}

	if err != nil {
		return fmt.Errorf("read comment post access: %w", err)
	}

	if !current.Equal(access) {
		return models.ErrCommentAccessChanged
	}

	return nil
}

func (r *Repository) GetEditableCommentPostID(ctx context.Context, commentID, userID uuid.UUID) (uuid.UUID, error) {
	const query = `SELECT post_id, deleted_at IS NOT NULL FROM comments WHERE id = $1 AND user_id = $2`

	var postID uuid.UUID
	var deleted bool
	err := r.pool.QueryRow(ctx, query, commentID, userID).Scan(&postID, &deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, models.ErrCommentNotFound
	}

	if err != nil {
		return uuid.Nil, fmt.Errorf("get editable comment: %w", err)
	}

	if deleted {
		return uuid.Nil, models.ErrCommentConflict
	}

	return postID, nil
}

func (r *Repository) UpdateComment(ctx context.Context, comment models.Comment, lastUpdatedAt time.Time, access models.CommentPostAccess) (*models.Comment, error) {
	const lockComment = `
		SELECT updated_at, deleted_at IS NOT NULL FROM comments
		WHERE id = $1 AND post_id = $2 AND user_id = $3 FOR NO KEY UPDATE`

	const update = `
		UPDATE comments SET text = $1
		WHERE id = $2
		RETURNING parent_id, created_at, updated_at`

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, comment.PostID, access); err != nil {
			return err
		}

		var deleted bool
		err := tx.QueryRow(ctx, lockComment, comment.ID, comment.PostID, comment.UserID).Scan(&comment.UpdatedAt, &deleted)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrCommentNotFound
		}

		if err != nil {
			return fmt.Errorf("lock comment: %w", err)
		}

		if deleted || !comment.UpdatedAt.Equal(lastUpdatedAt) {
			return models.ErrCommentConflict
		}

		if err := tx.QueryRow(ctx, update, comment.Text, comment.ID).
			Scan(&comment.ParentID, &comment.CreatedAt, &comment.UpdatedAt); err != nil {
			return fmt.Errorf("update comment: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &comment, nil
}

func (r *Repository) DeleteComment(ctx context.Context, commentID, userID uuid.UUID) error {
	const update = `UPDATE comments SET deleted_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`

	tag, err := r.pool.Exec(ctx, update, commentID, userID)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}

	if tag.RowsAffected() != 0 {
		return nil
	}

	const exists = `SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND user_id = $2)`
	var owned bool
	if err := r.pool.QueryRow(ctx, exists, commentID, userID).Scan(&owned); err != nil {
		return fmt.Errorf("find deleted comment: %w", err)
	}

	if !owned {
		return models.ErrCommentNotFound
	}

	return nil
}

func (r *Repository) GetCommentPostID(ctx context.Context, commentID uuid.UUID) (uuid.UUID, error) {
	const query = `SELECT post_id FROM comments WHERE id = $1 AND deleted_at IS NULL`

	var postID uuid.UUID
	err := r.pool.QueryRow(ctx, query, commentID).Scan(&postID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, models.ErrCommentNotFound
	}

	if err != nil {
		return uuid.Nil, fmt.Errorf("get comment post id: %w", err)
	}

	return postID, nil
}

func (r *Repository) LikeComment(ctx context.Context, commentID, postID, userID uuid.UUID, access models.CommentPostAccess) (int64, error) {
	const lockComment = `
		SELECT 1 FROM comments
		WHERE id = $1 AND post_id = $2 AND deleted_at IS NULL FOR NO KEY UPDATE`

	const insertLike = `
		INSERT INTO comment_likes (comment_id, user_id)
		VALUES ($1, $2) ON CONFLICT (comment_id, user_id) DO NOTHING`

	const getCount = `SELECT likes_count FROM comments WHERE id = $1`

	var count int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, postID, access); err != nil {
			return err
		}

		var found int
		err := tx.QueryRow(ctx, lockComment, commentID, postID).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrCommentNotFound
		}

		if err != nil {
			return fmt.Errorf("lock comment for reaction: %w", err)
		}

		if _, err := tx.Exec(ctx, insertLike, commentID, userID); err != nil {
			return fmt.Errorf("insert comment like: %w", err)
		}

		if err := tx.QueryRow(ctx, getCount, commentID).Scan(&count); err != nil {
			return fmt.Errorf("get comment likes count: %w", err)
		}

		return nil
	})

	return count, err
}

func (r *Repository) DeleteCommentLike(ctx context.Context, commentID, userID uuid.UUID) (int64, error) {
	const lockComment = `
		SELECT 1 FROM comments
		WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`

	const deleteLike = `DELETE FROM comment_likes WHERE comment_id = $1 AND user_id = $2`

	const getCount = `SELECT likes_count FROM comments WHERE id = $1`

	var count int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var found int
		err := tx.QueryRow(ctx, lockComment, commentID).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrCommentNotFound
		}

		if err != nil {
			return fmt.Errorf("lock comment for reaction: %w", err)
		}

		if _, err := tx.Exec(ctx, deleteLike, commentID, userID); err != nil {
			return fmt.Errorf("delete comment like: %w", err)
		}

		if err := tx.QueryRow(ctx, getCount, commentID).Scan(&count); err != nil {
			return fmt.Errorf("get comment likes count: %w", err)
		}

		return nil
	})

	if err != nil {
		return 0, err
	}

	return count, nil
}
