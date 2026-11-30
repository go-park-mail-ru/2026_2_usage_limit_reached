package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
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

func (r *Repository) CreatePost(ctx context.Context, userID *uuid.UUID, p models.Post) (uuid.UUID, error) {
	const query = `
		INSERT INTO post (author_id, title, body, status, published_at, publication_ends_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $4 = 'published' THEN now() END, $5)
		RETURNING id
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "create post"),
		slog.String("userID", userID.String()),
	)

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return uuid.Nil, fmt.Errorf("create post error: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var postID uuid.UUID
	err = tx.QueryRow(ctx, query, userID, p.Title, p.Body, p.Status, p.Access.PublicationEndsAt).Scan(&postID)
	if err != nil {
		err = postgres.ParseError(err)
		switch {
		case errors.Is(err, postgres.ErrFKViolation):
			return uuid.Nil, models.ErrInvalidAuthorID
		case errors.Is(err, postgres.ErrCheckViolation):
			return uuid.Nil, models.ErrPostValidation
		}
		return uuid.Nil, fmt.Errorf("create post error: %w", err)
	}

	if err := saveAccess(ctx, tx, postID, p.Access); err != nil {
		return uuid.Nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, mapAccessError(err)
	}
	return postID, nil
}

func (r *Repository) GetPost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error) {
	const query = `
		SELECT p.id, p.author_id, p.title,
			p.body,
			CASE
				WHEN p.status = 'published'
					AND p.publication_ends_at IS NOT NULL
					AND p.publication_ends_at <= statement_timestamp()
				THEN 'draft'
				ELSE p.status
			END AS status, 
			p.published_at, p.likes_count, p.created_at,
			CASE
				WHEN p.publication_ends_at IS NOT NULL
				AND p.publication_ends_at <= statement_timestamp()
				THEN GREATEST(p.updated_at, p.publication_ends_at)
				ELSE p.updated_at
			END AS updated_at,
			l.locked,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		WHERE p.id = $2
			AND (
				p.author_id = $1
				OR (
					p.status = 'published'
					AND (
						p.publication_ends_at IS NULL
						OR p.publication_ends_at > statement_timestamp()
					)
				)
			)
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get post"),
		slog.String("postID", postID.String()),
		slog.String("userID", uid(userID)),
	)

	post := &dto.PostInfo{}
	err := r.pool.QueryRow(ctx, query, userID, postID).Scan(
		&post.ID,
		&post.Author.ID,
		&post.Title,
		&post.Body,
		&post.Status,
		&post.PublishedAt,
		&post.LikesCount,
		&post.CreatedAt,
		&post.UpdatedAt,
		&post.Locked,
		&post.LikedByUser,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPostNotFound
		}
		return nil, fmt.Errorf("get post error: %w", err)
	}
	return post, nil
}

func (r *Repository) GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT 
			p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count,
			FALSE,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM post p
		WHERE p.author_id = $1
			AND p.status = 'published'
			AND (
				p.publication_ends_at IS NULL
				OR p.publication_ends_at > statement_timestamp()
			)
			AND ($2::timestamptz IS NULL OR (p.published_at, p.id) < ($2::timestamptz, $3::uuid))
		ORDER BY p.published_at DESC, p.id DESC
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get my new posts"),
		slog.String("userID", userID.String()),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get my new posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetMyOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT 
			p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count,
			FALSE,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM post p
		WHERE p.author_id = $1
			AND p.status = 'published'
			AND (
				p.publication_ends_at IS NULL
				OR p.publication_ends_at > statement_timestamp()
			)
			AND ($2::timestamptz IS NULL OR (p.published_at, p.id) > ($2::timestamptz, $3::uuid))
		ORDER BY p.published_at, p.id
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get my old posts"),
		slog.String("userID", userID.String()),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get my old posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetMyPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT 
			p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count,
			FALSE,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM post p
		WHERE p.author_id = $1
			AND p.status = 'published'
			AND (
				p.publication_ends_at IS NULL
				OR p.publication_ends_at > statement_timestamp()
			)
			AND ($2::bigint IS NULL OR (p.likes_count, p.published_at, p.id) < ($2::bigint, $3::timestamptz, $4::uuid))
		ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
		LIMIT $5
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get my popular posts"),
		slog.String("userID", userID.String()),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getPopularPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get my popular posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetMyNewDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT 
			p.id, p.author_id, p.title, p.body, p.updated_at, p.likes_count,
			FALSE, FALSE
		FROM post p
		WHERE p.author_id = $1
			AND (
				p.status = 'draft'
				OR (
					p.status = 'published'
					AND p.publication_ends_at IS NOT NULL
					AND p.publication_ends_at <= statement_timestamp()
				)
			)
			AND ($2::timestamptz IS NULL OR (p.updated_at, p.id) < ($2::timestamptz, $3::uuid))
		ORDER BY p.updated_at DESC, p.id DESC
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get my new drafts"),
		slog.String("userID", userID.String()),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get my new drafts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetMyOldDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT 
			p.id, p.author_id, p.title, p.body, p.updated_at, p.likes_count,
			FALSE, FALSE
		FROM post p
		WHERE p.author_id = $1
			AND (
				p.status = 'draft'
				OR (
					p.status = 'published'
					AND p.publication_ends_at IS NOT NULL
					AND p.publication_ends_at <= statement_timestamp()
				)
			)
			AND ($2::timestamptz IS NULL OR (p.updated_at, p.id) > ($2::timestamptz, $3::uuid))
		ORDER BY p.updated_at, p.id
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get my old drafts"),
		slog.String("userID", userID.String()),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get my old drafts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
			  AND ($3::timestamptz IS NULL OR (p.published_at, p.id) < ($3::timestamptz, $4::uuid))
			ORDER BY p.published_at DESC, p.id DESC
			LIMIT $5
		)
		SELECT p.id, p.author_id, p.title, p.body AS body_preview,
		       p.published_at, p.likes_count, l.locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.published_at DESC, p.id DESC
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get user new posts"),
		slog.String("author_id", authorID.String()),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	var (
		ts *time.Time
		id *uuid.UUID
	)
	if cursor != nil {
		ts, id = &cursor.PublishedOrUpdatedAt, &cursor.PostID
	}

	rows, err := r.pool.Query(ctx, query, userID, authorID, ts, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get user new posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user new posts error: %w", err)
	}

	return posts, nil
}

func (r *Repository) GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
			  AND ($3::timestamptz IS NULL OR (p.published_at, p.id) > ($3::timestamptz, $4::uuid))
			ORDER BY p.published_at ASC, p.id ASC
			LIMIT $5
		)
		SELECT p.id, p.author_id, p.title, p.body AS body_preview,
		       p.published_at, p.likes_count, l.locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.published_at ASC, p.id ASC
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get user old posts"),
		slog.String("author_id", authorID.String()),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	var (
		ts *time.Time
		id *uuid.UUID
	)
	if cursor != nil {
		ts, id = &cursor.PublishedOrUpdatedAt, &cursor.PostID
	}

	rows, err := r.pool.Query(ctx, query, userID, authorID, ts, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get user old posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user old posts error: %w", err)
	}

	return posts, nil
}

func (r *Repository) GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
			  AND ($3::bigint IS NULL OR (p.likes_count, p.published_at, p.id) < ($3::bigint, $4::timestamptz, $5::uuid))
			ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
			LIMIT $6
		)
		SELECT p.id, p.author_id, p.title, p.body AS body_preview,
		       p.published_at, p.likes_count, l.locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get user popular posts"),
		slog.String("author_id", authorID.String()),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	var (
		likes *int64
		ts    *time.Time
		id    *uuid.UUID
	)
	if cursor != nil {
		likes, ts, id = &cursor.Likes, &cursor.PublishedAt, &cursor.PostID
	}

	rows, err := r.pool.Query(ctx, query, userID, authorID, likes, ts, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get user popular posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user popular posts error: %w", err)
	}

	return posts, nil
}

func (r *Repository) GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
				p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
				AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
				AND ($2::timestamptz IS NULL OR (p.published_at, p.id) < ($2::timestamptz, $3::uuid))
			ORDER BY p.published_at DESC, p.id DESC
			LIMIT $4
		)
		SELECT 
			p.id, p.author_id, p.title,
			p.body AS body_preview,
			p.published_at, p.likes_count, l.locked,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.published_at DESC, p.id DESC
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get new posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get new posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
				p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
				AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
				AND ($2::timestamptz IS NULL OR (p.published_at, p.id) > ($2::timestamptz, $3::uuid))
			ORDER BY p.published_at, p.id
			LIMIT $4
		)
		SELECT 
			p.id, p.author_id, p.title,
			p.body AS body_preview,
			p.published_at, p.likes_count, l.locked,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.published_at, p.id
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get old posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getTimedPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get old posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			p.published_at, p.likes_count
			FROM post p
			WHERE p.status = 'published'
				AND (
					p.publication_ends_at IS NULL
					OR p.publication_ends_at > statement_timestamp()
				)
				AND ($2::bigint IS NULL OR (p.likes_count, p.published_at, p.id) < ($2::bigint, $3::timestamptz, $4::uuid))
			ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
			LIMIT $5
		)
		SELECT p.id, p.author_id, p.title,
				p.body AS body_preview,
				p.published_at, p.likes_count, l.locked,
				EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		CROSS JOIN LATERAL (
			SELECT (pa.post_id IS NOT NULL AND p.author_id IS DISTINCT FROM $1) AS locked
		) l
		ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get popular posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getPopularPosts(ctx, query, userID, cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("get popular posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) getTimedPosts(ctx context.Context, query string, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	var (
		ts *time.Time
		id *uuid.UUID
	)
	if cursor != nil {
		ts, id = &cursor.PublishedOrUpdatedAt, &cursor.PostID
	}

	rows, err := r.pool.Query(ctx, query, userID, ts, id, limit)
	if err != nil {
		return nil, err
	}
	posts, err := scanPosts(rows)
	if err != nil {
		return nil, err
	}
	return posts, nil
}

func (r *Repository) getPopularPosts(ctx context.Context, query string, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
	var (
		likes *int64
		ts    *time.Time
		id    *uuid.UUID
	)
	if cursor != nil {
		likes, ts, id = &cursor.Likes, &cursor.PublishedAt, &cursor.PostID
	}

	rows, err := r.pool.Query(ctx, query, userID, likes, ts, id, limit)
	if err != nil {
		return nil, err
	}
	posts, err := scanPosts(rows)
	if err != nil {
		return nil, err
	}
	return posts, nil
}

func scanPosts(rows pgx.Rows) ([]*dto.PostPreview, error) {
	posts := make([]*dto.PostPreview, 0)
	defer rows.Close()
	for rows.Next() {
		post := &dto.PostPreview{}
		err := rows.Scan(
			&post.ID,
			&post.Author.ID,
			&post.Title,
			&post.BodyPreview,
			&post.PublishedOrUpdatedAt,
			&post.LikesCount,
			&post.Locked,
			&post.LikedByUser,
		)
		if err != nil {
			return nil, err
		}
		posts = append(posts, post)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return posts, nil
}

func (r *Repository) UpdatePost(ctx context.Context, userID *uuid.UUID, p models.Post, lastUpdatedAt time.Time) error {
	const query = `
		UPDATE post SET
			title = $3,
			body   = $4,
			status = $5,
			published_at = CASE WHEN $5 = 'published'
								THEN COALESCE(published_at, now())
								ELSE published_at END,
			publication_ends_at = $7
		WHERE id = $1 AND author_id = $2
			AND CASE
				WHEN publication_ends_at IS NOT NULL
				AND publication_ends_at <= statement_timestamp()
				THEN GREATEST(updated_at, publication_ends_at)
				ELSE updated_at
			END = $6
	`
	const selectPost = `SELECT author_id, updated_at FROM post WHERE id = $1`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "update post"),
		slog.String("postID", p.ID.String()),
		slog.String("userID", userID.String()),
		slog.Time("lastUpdatedAt", lastUpdatedAt),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, query, p.ID, userID, p.Title, p.Body, p.Status, lastUpdatedAt, p.Access.PublicationEndsAt)
		if err != nil {
			err = postgres.ParseError(err)
			if errors.Is(err, postgres.ErrCheckViolation) {
				return models.ErrPostValidation
			}
			return fmt.Errorf("update post error: %w", err)
		}

		if result.RowsAffected() == 0 {
			var (
				id uuid.UUID
				ts time.Time
			)
			err := r.pool.QueryRow(ctx, selectPost, p.ID).Scan(
				&id,
				&ts,
			)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return models.ErrPostNotFound
			case err != nil:
				return fmt.Errorf("update post error: get post: %w", err)
			case id != *userID:
				r.logger.WarnContext(ctx, "update post: forbidden (not author)",
					slog.String("op", "update post"),
					slog.String("postID", p.ID.String()),
					slog.String("userID", userID.String()),
					slog.String("actualAuthorID", id.String()),
				)
				return models.ErrPostNotFound
			case !ts.Equal(lastUpdatedAt):
				r.logger.WarnContext(ctx, "update post: conflict (optimistic lock)",
					slog.String("op", "update post"),
					slog.String("postID", p.ID.String()),
					slog.String("userID", userID.String()),
					slog.Time("expectedUpdatedAt", lastUpdatedAt),
					slog.Time("actualUpdatedAt", ts),
				)
				return models.ErrPostConflict
			default:
				return models.ErrPostConflict
			}
		}

		return saveAccess(ctx, tx, p.ID, p.Access)
	})
	if err != nil {
		if errors.Is(postgres.ParseError(err), postgres.ErrCheckViolation) {
			return models.ErrInvalidAccessSchedule
		}
		return err
	}
	return nil
}

func (r *Repository) DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "delete post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	result, err := r.pool.Exec(ctx, `DELETE FROM post WHERE id = $1 AND author_id = $2`, postID, userID)
	if err != nil {
		return fmt.Errorf("delete post error: %w", err)
	}
	if result.RowsAffected() == 0 {
		return models.ErrPostNotFound
	}
	return nil
}

func (r *Repository) LikePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error) {
	const getPostAuthor = `
		SELECT p.author_id
		FROM post p
		WHERE p.id = $2
			AND p.status = 'published'
		FOR KEY SHARE OF p`
	const insertLike = `
		INSERT INTO post_like (post_id, user_id)
		VALUES ($1, $2)
		ON CONFLICT (post_id, user_id) DO NOTHING
		RETURNING id`
	const insertNotification = `
		INSERT INTO notification (user_id, event_kind, post_like_id)
		VALUES ($1, 'post_liked', $2)`
	const getLikesCount = `SELECT likes_count FROM post WHERE id = $1`

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "like post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	var likesCount int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var authorID uuid.UUID
		err := tx.QueryRow(ctx, getPostAuthor, userID, postID).Scan(&authorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPostNotFound
		}
		if err != nil {
			return fmt.Errorf("like post error: get post: %w", err)
		}

		var likeID uuid.UUID
		err = tx.QueryRow(ctx, insertLike, postID, userID).Scan(&likeID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// ничего не делаем при дупликате лайков
			r.logger.DebugContext(ctx, "like post: duplicate like (no-op)",
				slog.String("op", "like post"),
				slog.String("postID", postID.String()),
				slog.String("userID", userID.String()),
			)
		case err != nil:
			return fmt.Errorf("like post error: insert like: %w", err)
		case authorID != *userID:
			if _, err := tx.Exec(ctx, insertNotification, authorID, likeID); err != nil {
				return fmt.Errorf("like post error: insert notification: %w", err)
			}
		}

		if err := tx.QueryRow(ctx, getLikesCount, postID).Scan(&likesCount); err != nil {
			return fmt.Errorf("like post error: count likes: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return likesCount, nil
}

func (r *Repository) DeletePostLike(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error) {
	const deletePostLike = `DELETE FROM post_like WHERE post_id = $1 AND user_id = $2`
	const getLikesCount = `SELECT likes_count FROM post WHERE id = $1`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "unlike post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	if _, err := r.pool.Exec(ctx, deletePostLike, postID, userID); err != nil {
		return 0, fmt.Errorf("delete post like error: %w", err)
	}

	var likesCount int64
	if err := r.pool.QueryRow(ctx, getLikesCount, postID).Scan(&likesCount); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, models.ErrPostNotFound
		}
		return 0, fmt.Errorf("delete post like error: count likes: %w", err)
	}
	return likesCount, nil
}

func (r *Repository) GetPostAccessRequirements(ctx context.Context, postIDs []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error) {
	result := make(map[uuid.UUID]*uuid.UUID, len(postIDs))

	if len(postIDs) == 0 {
		return result, nil
	}

	const query = `
		SELECT
			pa.post_id,
			CASE
				WHEN active_stage.post_id IS NOT NULL THEN active_stage.subscription_type_id
				ELSE pa.subscription_type_id
			END AS required_tier_id
		FROM post_access pa
		LEFT JOIN LATERAL (
			SELECT
				pas.post_id,
				pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = pa.post_id
				AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE pa.post_id = ANY($1::uuid[])
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get post access requirements"),
		slog.Int("posts_count", len(postIDs)),
	)

	rows, err := r.pool.Query(ctx, query, postIDs)
	if err != nil {
		return nil, fmt.Errorf("get post access requirements: query: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			postID         uuid.UUID
			requiredTierID *uuid.UUID
		)

		if err := rows.Scan(&postID, &requiredTierID); err != nil {
			return nil, fmt.Errorf("get post access requirements: scan: %w", err)
		}

		result[postID] = requiredTierID
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get post access requirements: rows: %w", err)
	}

	return result, nil
}

func (r *Repository) GetPostAccess(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*models.PostAccess, error) {
	const (
		head = `
			SELECT p.publication_ends_at, pa.subscription_type_id
			FROM post p
			LEFT JOIN post_access pa ON pa.post_id = p.id
			WHERE p.id = $1 AND p.author_id = $2
		`
		stages = `
			SELECT starts_at, subscription_type_id
			FROM post_access_stage WHERE post_id = $1 ORDER BY starts_at
		`
	)

	a := &models.PostAccess{Schedule: []models.AccessStage{}}
	if err := r.pool.QueryRow(ctx, head, postID, userID).Scan(&a.PublicationEndsAt, &a.MinTierID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPostNotFound
		}
		return nil, fmt.Errorf("get post access: %w", err)
	}
	rows, err := r.pool.Query(ctx, stages, postID)
	if err != nil {
		return nil, fmt.Errorf("get post access stages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s models.AccessStage
		if err := rows.Scan(&s.StartsAt, &s.MinTierID); err != nil {
			return nil, fmt.Errorf("scan access stage: %w", err)
		}
		a.Schedule = append(a.Schedule, s)
	}
	return a, rows.Err()
}

func (r *Repository) DraftExpiredPosts(ctx context.Context, limit int) (int, error) {
	const query = `
		WITH expired_posts AS MATERIALIZED (
			SELECT id
			FROM post
			WHERE status = 'published'
			  AND publication_ends_at IS NOT NULL
			  AND publication_ends_at <= statement_timestamp()
			ORDER BY publication_ends_at, id
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE post AS p
		SET status = 'draft',
		    updated_at = statement_timestamp()
		FROM expired_posts AS ep
		WHERE p.id = ep.id
		  AND p.status = 'published'
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "draft expired posts"),
		slog.Int("limit", limit),
	)

	tag, err := r.pool.Exec(ctx, query, limit)
	if err != nil {
		return 0, fmt.Errorf("draft expired posts: %w", err)
	}

	return int(tag.RowsAffected()), nil
}

func saveAccess(ctx context.Context, tx pgx.Tx, postID uuid.UUID, a models.PostAccess) error {
	if a.MinTierID != nil {
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_access (post_id, subscription_type_id) VALUES ($1, $2)
			ON CONFLICT (post_id) DO UPDATE SET subscription_type_id = EXCLUDED.subscription_type_id`,
			postID, a.MinTierID); err != nil {
			return mapAccessError(err)
		}
	} else if _, err := tx.Exec(ctx, `DELETE FROM post_access WHERE post_id = $1`, postID); err != nil {
		return mapAccessError(err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM post_access_stage WHERE post_id = $1`, postID); err != nil {
		return mapAccessError(err)
	}
	for _, s := range a.Schedule {
		if _, err := tx.Exec(ctx, `
			INSERT INTO post_access_stage (post_id, starts_at, subscription_type_id) VALUES ($1, $2, $3)`,
			postID, s.StartsAt, s.MinTierID); err != nil {
			return mapAccessError(err)
		}
	}
	return nil
}

func mapAccessError(err error) error {
	err = postgres.ParseError(err)
	switch {
	case errors.Is(err, postgres.ErrFKViolation):
		return models.ErrInvalidMinTier
	case errors.Is(err, postgres.ErrCheckViolation):
		return models.ErrInvalidAccessSchedule
	}
	return fmt.Errorf("save post access: %w", err)
}

func uid(id *uuid.UUID) string {
	if id == nil {
		return "-"
	}
	return id.String()
}
