package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) SearchAuthors(ctx context.Context, query string, categories []string, cursor *dto.AuthorSearchCursor, limit int) ([]*models.AuthorCard, error) {
	var (
		nickname *string
		id       *uuid.UUID
		pattern  any
	)
	if cursor != nil {
		nickname, id = &cursor.Nickname, &cursor.ID
	}

	if query != "" {
		pattern = "%" + util.EscapeLike(query) + "%"
	}

	var categoryFilter []string
	if len(categories) > 0 {
		categoryFilter = categories
	}

	const sqlQuery = `SELECT a.id, u.username, u.nickname, a.bio, u.avatar_key
		FROM author a
		JOIN "user" u ON u.id = a.id
		WHERE u.status = 'active'
			AND ($1::text IS NULL OR u.username ILIKE $1 OR u.nickname ILIKE $1)
			AND ($2::text[] IS NULL OR a.category = ANY($2::text[]))
			AND ($3::text IS NULL OR (lower(u.nickname), u.id) > (lower($3::text), $4::uuid))
		ORDER BY lower(u.nickname), u.id
		LIMIT $5`
	args := []any{pattern, categoryFilter, nickname, id, limit}

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "search authors"),
		slog.Bool("hasQuery", query != ""),
		slog.Int("categories", len(categories)),
		slog.Bool("hasCursor", cursor != nil),
		slog.Int("limit", limit),
	)

	rows, err := r.pool.Query(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search authors error: %w", err)
	}
	defer rows.Close()

	authors := make([]*models.AuthorCard, 0)
	for rows.Next() {
		var author models.AuthorCard
		if err := rows.Scan(&author.ID, &author.Username, &author.Nickname, &author.Bio, &author.AvatarKey); err != nil {
			return nil, fmt.Errorf("search authors scan error: %w", err)
		}

		authors = append(authors, &author)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search authors error: %w", err)
	}

	return authors, nil
}

func (r *Repository) CreateAuthor(ctx context.Context, id uuid.UUID, bio string, category *string) (*models.AuthorCard, error) {
	const insert = `
		INSERT INTO author (id, bio, category)
		VALUES ($1, $2, COALESCE($3, 'Другое'))
		ON CONFLICT (id) DO NOTHING
	`
	const selectAuthor = `
		SELECT a.id, u.username, u.nickname, a.bio, a.category
		FROM author a
		JOIN "user" u ON u.id = a.id
		WHERE a.id = $1
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "create author"),
		slog.String("author_id", id.String()),
	)

	if _, err := r.pool.Exec(ctx, insert, id, bio, category); err != nil {
		return nil, fmt.Errorf("create author error: %w", err)
	}

	var author models.AuthorCard
	err := r.pool.QueryRow(ctx, selectAuthor, id).Scan(
		&author.ID, &author.Username, &author.Nickname, &author.Bio, &author.Category,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrAuthorNotFound
		}

		return nil, fmt.Errorf("create author error: %w", err)
	}

	return &author, nil
}
