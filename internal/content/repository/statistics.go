package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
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

const postStatisticsQuery = `
	SELECT p.id, p.title, p.cover_media_id, p.published_at,
		(SELECT COUNT(*) FROM post_view v
		 WHERE v.post_id = p.id AND v.created_at >= $2 AND v.created_at < $3) AS views_count,
		(SELECT COUNT(*) FROM post_like l
		 WHERE l.post_id = p.id AND l.created_at >= $2 AND l.created_at < $3) AS likes_count
	FROM post p
	WHERE p.author_id = $1 AND p.published_at IS NOT NULL
		AND ($4::text = '' OR p.title ILIKE $4)
`

// для поиска
func statisticsQueryArgs(params dto.PostStatisticsQuery) []any {
	pattern := ""
	if params.Query != "" {
		pattern = "%" + util.EscapeLike(params.Query) + "%"
	}
	return []any{params.AuthorID, params.From, params.To, pattern}
}

func (r *Repository) GetStatisticsPostsByIDs(ctx context.Context, params dto.PostStatisticsQuery, ids []uuid.UUID) ([]dto.PostStatisticsItem, error) {
	query := postStatisticsQuery + ` AND p.id = ANY($5::uuid[])`
	args := append(statisticsQueryArgs(params), ids)
	return r.getStatisticsPosts(ctx, query, args)
}

func (r *Repository) GetStatisticsPosts(ctx context.Context, params dto.PostStatisticsQuery, after *dto.PostStatisticsCursor, limit int) ([]dto.PostStatisticsItem, error) {
	var (
		id          *uuid.UUID
		publishedAt *time.Time
		value       int64
	)
	if after != nil {
		id, publishedAt, value = &after.PostID, after.PublishedAt, after.Value
	}

	const base = `WITH statistics AS (` + postStatisticsQuery + `) SELECT * FROM statistics `

	args := append(statisticsQueryArgs(params), id)
	var query string
	switch params.Sort {
	case dto.PostStatisticsSortNew: // простая DESC сортировка по времени публикации
		query = base + `
			WHERE $5::uuid IS NULL OR (published_at, id) < ($6, $5)
			ORDER BY published_at DESC, id DESC LIMIT $7`
		args = append(args, publishedAt)
	case dto.PostStatisticsSortOld: // простая ASC сортировка по времени публикации
		query = base + `
			WHERE $5::uuid IS NULL OR (published_at, id) > ($6, $5)
			ORDER BY published_at ASC, id ASC LIMIT $7`
		args = append(args, publishedAt)
	case dto.PostStatisticsSortViewsDesc, dto.PostStatisticsSortViewsAsc,
		dto.PostStatisticsSortLikesDesc, dto.PostStatisticsSortLikesAsc: // выбираем field для сортировки, знак сравнения и направление
		field := "views_count"
		if params.Sort == dto.PostStatisticsSortLikesDesc || params.Sort == dto.PostStatisticsSortLikesAsc {
			field = "likes_count"
		}
		comparison, direction := "<", "DESC"
		if params.Sort == dto.PostStatisticsSortViewsAsc || params.Sort == dto.PostStatisticsSortLikesAsc {
			comparison, direction = ">", "ASC"
		}
		query = base + fmt.Sprintf(`
			WHERE $5::uuid IS NULL OR %[1]s %[2]s $7
				OR (%[1]s = $7 AND (published_at, id) < ($6, $5))
			ORDER BY %[1]s %[3]s, published_at DESC, id DESC LIMIT $8`, field, comparison, direction) // Sprintf подставляет только ранее определенные в коде строки
		args = append(args, publishedAt, value)
	default:
		return nil, fmt.Errorf("unsupported post statistics sort: %q", params.Sort)
	}
	return r.getStatisticsPosts(ctx, query, append(args, limit))
}

func (r *Repository) getStatisticsPosts(ctx context.Context, query string, args []any) ([]dto.PostStatisticsItem, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get statistics posts: query: %w", err)
	}
	defer rows.Close()

	items := make([]dto.PostStatisticsItem, 0)
	for rows.Next() {
		item := dto.PostStatisticsItem{ViewsCount: new(int64), LikesCount: new(int64)}
		if err := rows.Scan(
			&item.ID,
			&item.Title,
			&item.CoverMediaID,
			&item.PublishedAt,
			item.ViewsCount,
			item.LikesCount,
		); err != nil {
			return nil, fmt.Errorf("get statistics posts: scan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get statistics posts: rows: %w", err)
	}
	return items, nil
}
