package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const outboxTable = "content_event_outbox"

type Repository struct {
	pool   postgres.DB
	logger *slog.Logger
	outbox *outbox.Writer
}

func NewRepository(db *postgres.DBClient, logger *slog.Logger) *Repository {
	return &Repository{
		pool:   db.Pool,
		logger: logger,
		outbox: outbox.NewWriter(outboxTable),
	}
}

func (r *Repository) CreatePost(ctx context.Context, userID *uuid.UUID, p models.Post) (uuid.UUID, error) {
	var postID uuid.UUID
	err := r.WithinPostTx(ctx, func(tx usecase.PostTx) error {
		var err error
		postID, err = tx.CreatePost(ctx, userID, p)
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}

	return postID, nil
}

func (r postTx) CreatePost(ctx context.Context, userID *uuid.UUID, p models.Post) (uuid.UUID, error) {
	const query = `
		INSERT INTO post (author_id, title, body, search_text, status, published_at, publication_ends_at, cover_media_id)
		VALUES ($1, $2, $3, $4, $5, CASE WHEN $5 = 'published' THEN statement_timestamp() END, $6, $7)
		RETURNING id
	`

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "create post"),
		slog.String("userID", userID.String()),
	)

	var postID uuid.UUID
	if p.CoverMediaID != nil {
		if err := checkCoverMedia(ctx, r.tx, *userID, *p.CoverMediaID); err != nil {
			return uuid.Nil, fmt.Errorf("create post error: %w", err)
		}
	}

	err := r.tx.QueryRow(ctx, query,
		userID, p.Title, p.Body, p.SearchText, p.Status, p.Access.PublicationEndsAt, p.CoverMediaID,
	).Scan(&postID)
	if err != nil {
		err = postgres.ParseError(err)
		switch {
		case errors.Is(err, postgres.ErrFKViolation):
			if p.CoverMediaID != nil {
				return uuid.Nil, models.ErrPostValidation
			}
			return uuid.Nil, models.ErrInvalidAuthorID
		case errors.Is(err, postgres.ErrCheckViolation):
			return uuid.Nil, models.ErrPostValidation
		}
		return uuid.Nil, fmt.Errorf("create post error: %w", err)
	}

	if err := saveAccess(ctx, r.tx, postID, p.Access); err != nil {
		return uuid.Nil, err
	}

	if len(p.Attachments) == 0 {
		return postID, nil
	}

	if err := checkMediaOwnership(ctx, r.tx, *userID, p.Attachments); err != nil {
		return uuid.Nil, fmt.Errorf("create post error: %w", err)
	}

	if err := insertPostBlocks(ctx, r.tx, postID, p.Attachments); err != nil {
		return uuid.Nil, fmt.Errorf("create post error: %w", err)
	}

	return postID, nil
}

func (r *Repository) GetPost(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error) {
	visible := visibleExpr(1, 3)

	query := `
		SELECT p.id, p.author_id, p.title,
			CASE WHEN ` + visible + ` THEN p.body ELSE '' END AS body,
			CASE
				WHEN p.status = 'published' AND NOT ` + livePostExpr + `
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
			NOT ` + visible + ` AS locked,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
			p.cover_media_id
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE p.id = $2
			AND (
				p.author_id = $1
				OR (p.status = 'published' AND ` + livePostExpr + `)
			)
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get post"),
		slog.String("postID", postID.String()),
		slog.String("userID", uid(userID)),
	)

	post := &dto.PostInfo{Attachments: make([]*dto.Attachment, 0)}
	err := r.pool.QueryRow(ctx, query, userID, postID, tiers).Scan(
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
		&post.CoverMediaID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPostNotFound
		}
		return nil, fmt.Errorf("get post error: %w", err)
	}

	if post.Locked {
		return post, nil
	}

	attachments, err := r.getPostAttachments(ctx, postID)
	if err != nil {
		return nil, fmt.Errorf("get post error: get attachments: %w", err)
	}
	post.Attachments = attachments

	return post, nil
}

func (r *Repository) GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	const query = `
		SELECT
			p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count,
			FALSE,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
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
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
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
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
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
			FALSE, FALSE,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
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
			FALSE, FALSE,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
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

func (r *Repository) GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error) {
	visible := visibleExpr(1, 5)

	query := `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count, p.cover_media_id
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND ` + livePostExpr + `
			  AND ($3::timestamptz IS NULL OR (p.published_at, p.id) < ($3::timestamptz, $4::uuid))
			ORDER BY p.published_at DESC, p.id DESC
			LIMIT $6
		)
		SELECT p.id, p.author_id, p.title,
		       CASE WHEN ` + visible + ` THEN p.body ELSE '' END AS body_preview,
		       p.published_at, p.likes_count, NOT ` + visible + ` AS locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
		       p.cover_media_id,
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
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

	rows, err := r.pool.Query(ctx, query, userID, authorID, ts, id, tiers, limit)
	if err != nil {
		return nil, fmt.Errorf("get user new posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user new posts error: %w", err)
	}

	return posts, nil
}

func (r *Repository) GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error) {
	visible := visibleExpr(1, 5)

	query := `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count, p.cover_media_id
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND ` + livePostExpr + `
			  AND ($3::timestamptz IS NULL OR (p.published_at, p.id) > ($3::timestamptz, $4::uuid))
			ORDER BY p.published_at ASC, p.id ASC
			LIMIT $6
		)
		SELECT p.id, p.author_id, p.title,
		       CASE WHEN ` + visible + ` THEN p.body ELSE '' END AS body_preview,
		       p.published_at, p.likes_count, NOT ` + visible + ` AS locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
		       p.cover_media_id,
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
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

	rows, err := r.pool.Query(ctx, query, userID, authorID, ts, id, tiers, limit)
	if err != nil {
		return nil, fmt.Errorf("get user old posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user old posts error: %w", err)
	}

	return posts, nil
}

func (r *Repository) GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error) {
	visible := visibleExpr(1, 6)

	query := `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body,
			       p.published_at, p.likes_count, p.cover_media_id
			FROM post p
			WHERE p.status = 'published'
			  AND p.author_id = $2
			  AND ` + livePostExpr + `
			  AND ($3::bigint IS NULL OR (p.likes_count, p.published_at, p.id) < ($3::bigint, $4::timestamptz, $5::uuid))
			ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC
			LIMIT $7
		)
		SELECT p.id, p.author_id, p.title,
		       CASE WHEN ` + visible + ` THEN p.body ELSE '' END AS body_preview,
		       p.published_at, p.likes_count, NOT ` + visible + ` AS locked,
		       EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
		       p.cover_media_id,
		       (SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
		FROM page p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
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

	rows, err := r.pool.Query(ctx, query, userID, authorID, likes, ts, id, tiers, limit)
	if err != nil {
		return nil, fmt.Errorf("get user popular posts error: %w", err)
	}

	posts, err := scanPosts(rows)
	if err != nil {
		return nil, fmt.Errorf("get user popular posts error: %w", err)
	}

	return posts, nil
}

const livePostExpr = `(p.publication_ends_at IS NULL OR p.publication_ends_at > statement_timestamp())`

const activeTierExpr = `
	CASE WHEN active_stage.starts_at IS NOT NULL
			THEN active_stage.subscription_type_id
		ELSE pa.subscription_type_id END`

func visibleExpr(userArg, tiersArg int) string {
	return fmt.Sprintf(
		`(COALESCE(p.author_id = $%d, false) OR %s IS NULL OR COALESCE(%s = ANY($%d::uuid[]), false))`,
		userArg, activeTierExpr, activeTierExpr, tiersArg,
	)
}

type feedCursor struct {
	condition string
	args      []any
}

func (r *Repository) GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error) {
	query, args := buildFeedQuery(
		userID,
		timedFeedCursor(cursor, `AND ($2::timestamptz IS NULL OR (p.published_at, p.id) < ($2::timestamptz, $3::uuid))`),
		`p.published_at DESC, p.id DESC`,
		filters,
		limit,
	)

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get new posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getFeedPosts(ctx, query, args)
	if err != nil {
		return nil, fmt.Errorf("get new posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error) {
	query, args := buildFeedQuery(
		userID,
		timedFeedCursor(cursor, `AND ($2::timestamptz IS NULL OR (p.published_at, p.id) > ($2::timestamptz, $3::uuid))`),
		`p.published_at, p.id`,
		filters,
		limit,
	)

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get old posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getFeedPosts(ctx, query, args)
	if err != nil {
		return nil, fmt.Errorf("get old posts error: %w", err)
	}
	return posts, nil
}

func (r *Repository) GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error) {
	query, args := buildFeedQuery(
		userID,
		popularFeedCursor(cursor, `AND ($2::bigint IS NULL OR (p.likes_count, p.published_at, p.id) < ($2::bigint, $3::timestamptz, $4::uuid))`),
		`p.likes_count DESC, p.published_at DESC, p.id DESC`,
		filters,
		limit,
	)

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get popular posts"),
		slog.String("userID", uid(userID)),
		slog.Int("limit", limit),
		slog.Bool("hasCursor", cursor != nil),
	)

	posts, err := r.getFeedPosts(ctx, query, args)
	if err != nil {
		return nil, fmt.Errorf("get popular posts error: %w", err)
	}
	return posts, nil
}

func timedFeedCursor(cursor *dto.TimedPostsCursor, condition string) feedCursor {
	if cursor == nil {
		return feedCursor{
			condition: condition,
			args:      []any{(*time.Time)(nil), (*uuid.UUID)(nil)},
		}
	}

	return feedCursor{
		condition: condition,
		args:      []any{&cursor.PublishedOrUpdatedAt, &cursor.PostID},
	}
}

func popularFeedCursor(cursor *dto.PopularPostsCursor, condition string) feedCursor {
	if cursor == nil {
		return feedCursor{
			condition: condition,
			args:      []any{(*int64)(nil), (*time.Time)(nil), (*uuid.UUID)(nil)},
		}
	}

	return feedCursor{
		condition: condition,
		args:      []any{&cursor.Likes, &cursor.PublishedAt, &cursor.PostID},
	}
}

func buildFeedQuery(userID *uuid.UUID, cursor feedCursor, orderBy string, filters dto.FeedFilters, limit int) (string, []any) {
	args := make([]any, 0, 1+len(cursor.args)+6)
	args = append(args, userID)
	args = append(args, cursor.args...)

	tiersArg := len(args) + 1
	args = append(args, filters.AccessibleTiers)

	whereSQL, filterArgs := buildFeedFilters(filters, len(args)+1, tiersArg)
	args = append(args, filterArgs...)

	limitArg := len(args) + 1
	args = append(args, limit)

	visible := visibleExpr(1, tiersArg)

	query := `
		WITH page AS (
			SELECT p.id, p.author_id, p.title, p.body, p.published_at, p.likes_count, p.cover_media_id,
				NOT ` + visible + ` AS locked
			FROM post p
			LEFT JOIN post_access pa ON pa.post_id = p.id
			LEFT JOIN LATERAL (
				SELECT pas.starts_at, pas.subscription_type_id
				FROM post_access_stage pas
				WHERE pas.post_id = p.id AND pas.starts_at <= now()
				ORDER BY pas.starts_at DESC
				LIMIT 1
			) active_stage ON TRUE
			WHERE p.status = 'published'
				AND ` + livePostExpr + `
				` + cursor.condition + `
				` + whereSQL + `
			ORDER BY ` + orderBy + `
			LIMIT $` + strconv.Itoa(limitArg) + `
		)
		SELECT
			p.id, p.author_id, p.title,
			CASE WHEN p.locked THEN '' ELSE p.body END AS body_preview,
			p.published_at, p.likes_count, p.locked,
			EXISTS (SELECT 1 FROM post_like pl WHERE pl.post_id = p.id AND pl.user_id = $1) AS liked_by_me,
			p.cover_media_id,
			(SELECT count(*) FROM comments c WHERE c.post_id = p.id AND c.deleted_at IS NULL) AS comments_count
		FROM page p
		ORDER BY ` + orderBy + `
	`

	return query, args
}

func buildFeedFilters(filters dto.FeedFilters, nextArg, tiersArg int) (string, []any) {
	conditions := make([]string, 0, 4)
	args := make([]any, 0, 3)
	visibility := visibleExpr(1, tiersArg)

	if filters.Query != "" {
		args = append(args, "%"+util.EscapeLike(filters.Query)+"%")
		conditions = append(conditions, fmt.Sprintf(
			"(p.title ILIKE $%d OR (%s AND p.search_text ILIKE $%d))",
			nextArg, visibility, nextArg,
		))
		nextArg++
	}

	if filters.Tag != "" {
		args = append(args, filters.Tag)
		conditions = append(conditions, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM author a WHERE a.id = p.author_id AND a.category = $%d)",
			nextArg,
		))
		nextArg++
	}

	if filters.AttachmentType != "" {
		args = append(args, filters.AttachmentType)
		conditions = append(conditions, fmt.Sprintf(
			"%s AND EXISTS (SELECT 1 FROM post_block pb JOIN media m ON m.id = pb.media_id WHERE pb.post_id = p.id AND ($%d = 'any' OR m.media_type = $%d))",
			visibility, nextArg, nextArg,
		))
	}

	if filters.AccessibleOnly {
		conditions = append(conditions, visibility)
	}

	if len(conditions) == 0 {
		return "", args
	}

	return "AND " + strings.Join(conditions, " AND "), args
}

func (r *Repository) getFeedPosts(ctx context.Context, query string, args []any) ([]*dto.PostPreview, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	return scanPosts(rows)
}

func (r *Repository) getTimedPosts(ctx context.Context, query string, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
	var (
		ts *time.Time
		id *uuid.UUID
	)
	if cursor != nil {
		ts, id = &cursor.PublishedOrUpdatedAt, &cursor.PostID
	}

	args := make([]any, 0, 4)
	args = append(args, userID, ts, id)
	args = append(args, limit)

	return r.getFeedPosts(ctx, query, args)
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

	args := make([]any, 0, 5)
	args = append(args, userID, likes, ts, id)
	args = append(args, limit)

	return r.getFeedPosts(ctx, query, args)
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
			&post.CoverMediaID,
			&post.CommentsCount,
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

func (r *Repository) UpdatePost(ctx context.Context, userID *uuid.UUID, p models.Post, lastUpdatedAt time.Time) ([]string, error) {
	var detachedKeys []string
	err := r.WithinPostTx(ctx, func(tx usecase.PostTx) error {
		var err error
		detachedKeys, err = tx.UpdatePost(ctx, userID, p, lastUpdatedAt)
		return err
	})
	if err != nil {
		return nil, err
	}

	return detachedKeys, nil
}

func (r postTx) UpdatePost(ctx context.Context, userID *uuid.UUID, p models.Post, lastUpdatedAt time.Time) ([]string, error) {
	const (
		query = `
			UPDATE post SET
				title = $3,
				body   = $4,
				search_text = $5,
				status = $6,
				cover_media_id = CASE WHEN $8 THEN $9::uuid ELSE cover_media_id END,
				published_at = CASE WHEN $6 = 'published'
									THEN COALESCE(published_at, statement_timestamp())
									ELSE published_at END,
				publication_ends_at = $10
			WHERE id = $1 AND author_id = $2
				AND CASE
					WHEN publication_ends_at IS NOT NULL
					AND publication_ends_at <= statement_timestamp()
					THEN GREATEST(updated_at, publication_ends_at)
					ELSE updated_at
				END = $7
		`
		deleteBlocks = `DELETE FROM post_block WHERE post_id = $1`
	)

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "update post"),
		slog.String("postID", p.ID.String()),
		slog.String("userID", userID.String()),
		slog.Time("lastUpdatedAt", lastUpdatedAt),
	)

	if p.CoverSet && p.CoverMediaID != nil {
		if err := checkCoverMedia(ctx, r.tx, *userID, *p.CoverMediaID); err != nil {
			return nil, fmt.Errorf("update post error: %w", err)
		}
	}

	result, err := r.tx.Exec(ctx, query,
		p.ID, userID, p.Title, p.Body, p.SearchText, p.Status, lastUpdatedAt,
		p.CoverSet, p.CoverMediaID, p.Access.PublicationEndsAt,
	)
	if err != nil {
		err = postgres.ParseError(err)
		if errors.Is(err, postgres.ErrFKViolation) || errors.Is(err, postgres.ErrCheckViolation) {
			return nil, models.ErrPostValidation
		}
		return nil, fmt.Errorf("update post error: %w", err)
	}

	if result.RowsAffected() == 0 {
		return nil, r.resolvePostUpdateFailure(ctx, r.tx, p.ID, *userID, lastUpdatedAt)
	}

	if err := saveAccess(ctx, r.tx, p.ID, p.Access); err != nil {
		return nil, err
	}

	if len(p.Attachments) > 0 {
		if err := checkMediaOwnership(ctx, r.tx, *userID, p.Attachments); err != nil {
			return nil, fmt.Errorf("update post error: %w", err)
		}
	}

	previous, err := selectPostMediaIDs(ctx, r.tx, p.ID)
	if err != nil {
		return nil, fmt.Errorf("update post error: %w", err)
	}

	if _, err := r.tx.Exec(ctx, deleteBlocks, p.ID); err != nil {
		return nil, fmt.Errorf("update post error: delete blocks: %w", err)
	}

	if len(p.Attachments) > 0 {
		if err := insertPostBlocks(ctx, r.tx, p.ID, p.Attachments); err != nil {
			return nil, fmt.Errorf("update post error: %w", err)
		}
	}

	keys, err := deleteDetachedMedia(ctx, r.tx, *userID, previous)
	if err != nil {
		return nil, fmt.Errorf("update post error: %w", err)
	}

	return keys, nil
}

// resolvePostUpdateFailure разбирает причину, по которой UPDATE post не затронул строку
func (r postTx) resolvePostUpdateFailure(ctx context.Context, tx pgx.Tx, postID, userID uuid.UUID, lastUpdatedAt time.Time) error {
	var (
		authorID uuid.UUID
		ts       time.Time
	)
	err := tx.QueryRow(ctx, `SELECT author_id, updated_at FROM post WHERE id = $1`, postID).Scan(
		&authorID,
		&ts,
	)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return models.ErrPostNotFound
	case err != nil:
		return fmt.Errorf("update post error: get post: %w", err)
	case authorID != userID:
		r.logger.WarnContext(ctx, "update post: forbidden (not author)",
			slog.String("op", "update post"),
			slog.String("postID", postID.String()),
			slog.String("userID", userID.String()),
			slog.String("actualAuthorID", authorID.String()),
		)
		return models.ErrPostNotFound
	case !ts.Equal(lastUpdatedAt):
		r.logger.WarnContext(ctx, "update post: conflict (optimistic lock)",
			slog.String("op", "update post"),
			slog.String("postID", postID.String()),
			slog.String("userID", userID.String()),
			slog.Time("expectedUpdatedAt", lastUpdatedAt),
			slog.Time("actualUpdatedAt", ts),
		)
		return models.ErrPostConflict
	default:
		return models.ErrPostConflict
	}
}

func (r *Repository) DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) ([]string, error) {
	const query = `UPDATE post SET status = 'archived' WHERE id = $1 AND author_id = $2`

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "delete post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	detachedKeys := make([]string, 0)
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		mediaIDs, err := selectPostMediaIDs(ctx, tx, postID)
		if err != nil {
			return fmt.Errorf("delete post error: %w", err)
		}

		result, err := tx.Exec(ctx, query, postID, userID)
		if err != nil {
			return fmt.Errorf("delete post error: %w", err)
		}
		if result.RowsAffected() == 0 {
			return models.ErrPostNotFound
		}

		keys, err := deleteDetachedMedia(ctx, tx, *userID, mediaIDs)
		if err != nil {
			return fmt.Errorf("delete post error: %w", err)
		}
		detachedKeys = keys

		return nil
	})
	if err != nil {
		return nil, err
	}
	return detachedKeys, nil
}

func (r *Repository) LikePost(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, postID uuid.UUID) (int64, error) {
	getPostAuthor := `
		SELECT p.author_id
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE p.id = $2
			AND p.status = 'published'
			AND ` + livePostExpr + `
			AND ` + visibleExpr(1, 3) + `
		FOR NO KEY UPDATE OF p`

	const (
		insertLike = `
			INSERT INTO post_like (post_id, user_id, created_at)
			VALUES ($1, $2, statement_timestamp())
			ON CONFLICT (post_id, user_id) DO NOTHING
			RETURNING id, created_at`

		insertLikeFact = `
			INSERT INTO post_like_notification_fact (post_id, user_id, like_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (post_id, user_id) DO NOTHING`

		getLikesCount = `SELECT likes_count FROM post WHERE id = $1`
	)

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "like post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	var likesCount int64

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var authorID uuid.UUID

		err := tx.QueryRow(ctx, getPostAuthor, userID, postID, tiers).Scan(&authorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPostNotFound
		}

		if err != nil {
			return fmt.Errorf("like post error: get post: %w", err)
		}

		var (
			likeID     uuid.UUID
			occurredAt time.Time
		)

		err = tx.QueryRow(ctx, insertLike, postID, userID).Scan(&likeID, &occurredAt)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			r.logger.DebugContext(ctx, "like post: duplicate like (no-op)",
				slog.String("op", "like post"),
				slog.String("postID", postID.String()),
				slog.String("userID", userID.String()),
			)
		case err != nil:
			return fmt.Errorf("like post error: insert like: %w", err)
		case authorID != *userID:
			fact, err := tx.Exec(ctx, insertLikeFact, postID, userID, likeID)
			if err != nil {
				return fmt.Errorf("like post error: insert notification fact: %w", err)
			}

			if fact.RowsAffected() == 1 {
				payload := contentcontract.PostLiked{
					LikeID: likeID, PostID: postID, PostAuthorID: authorID, LikerID: *userID,
				}
				if err := r.enqueueLikeEvent(ctx, tx, occurredAt, payload); err != nil {
					return err
				}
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
	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "unlike post"),
		slog.String("postID", postID.String()),
		slog.String("userID", userID.String()),
	)

	const (
		lockPost   = `SELECT author_id FROM post WHERE id = $1 FOR NO KEY UPDATE`
		deleteLike = `
			WITH removed AS (
				DELETE FROM post_like
				WHERE post_id = $1 AND user_id = $2
				RETURNING id
			)
			SELECT removed.id, statement_timestamp()
			FROM removed
			JOIN post_like_notification_fact f
			  ON f.post_id = $1 AND f.user_id = $2 AND f.like_id = removed.id`
		getLikesCount = `SELECT likes_count FROM post WHERE id = $1`
	)

	var count int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var authorID uuid.UUID
		if err := tx.QueryRow(ctx, lockPost, postID).Scan(&authorID); err != nil {
			return mapCommentQueryError(err, "lock post for unlike", models.ErrPostNotFound)
		}

		payload := contentcontract.PostUnliked{PostID: postID, PostAuthorID: authorID, LikerID: *userID}
		likeID, occurredAt, err := deleteNotifiedLike(ctx, tx, deleteLike, postID, *userID)
		if err != nil {
			return fmt.Errorf("unlike post: %w", err)
		}
		if likeID != uuid.Nil {
			payload.LikeID = likeID
			if err := r.enqueueLikeEvent(ctx, tx, occurredAt, payload); err != nil {
				return err
			}
		}

		if err := tx.QueryRow(ctx, getLikesCount, postID).Scan(&count); err != nil {
			return fmt.Errorf("get post likes count: %w", err)
		}

		return nil
	})

	return count, err
}

func (r *Repository) GetPostAccessRequirements(ctx context.Context, postIDs []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error) {
	result := make(map[uuid.UUID]*uuid.UUID, len(postIDs))

	if len(postIDs) == 0 {
		return result, nil
	}

	query := `
		SELECT
			p.id,
			` + activeTierExpr + ` AS required_tier_id
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE p.id = ANY($1::uuid[])
			AND ` + activeTierExpr + ` IS NOT NULL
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

func (r *Repository) GetNotificationPostCandidates(ctx context.Context, postIDs []uuid.UUID) ([]*models.NotificationPostCandidate, error) {
	if len(postIDs) == 0 {
		return []*models.NotificationPostCandidate{}, nil
	}

	query := `
		SELECT
			p.id,
			p.title,
			p.author_id,
			p.status,
			` + livePostExpr + ` AS live,
			` + activeTierExpr + ` AS required_tier_id
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT pas.starts_at, pas.subscription_type_id
			FROM post_access_stage pas
			WHERE pas.post_id = p.id
				AND pas.starts_at <= now()
			ORDER BY pas.starts_at DESC
			LIMIT 1
		) active_stage ON TRUE
		WHERE p.id = ANY($1::uuid[])
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get notification post candidates"),
		slog.Int("posts_count", len(postIDs)),
	)

	rows, err := r.pool.Query(ctx, query, postIDs)
	if err != nil {
		return nil, fmt.Errorf("get notification post candidates: query: %w", err)
	}
	defer rows.Close()

	result := make([]*models.NotificationPostCandidate, 0, len(postIDs))
	for rows.Next() {
		candidate := &models.NotificationPostCandidate{}
		if err := rows.Scan(
			&candidate.ID,
			&candidate.Title,
			&candidate.AuthorID,
			&candidate.Status,
			&candidate.Live,
			&candidate.RequiredTierID,
		); err != nil {
			return nil, fmt.Errorf("get notification post candidates: scan: %w", err)
		}
		result = append(result, candidate)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get notification post candidates: rows: %w", err)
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
