package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	result := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

// Проверяет, что все медиа существуют и принадлежат автору
func (r *Repository) checkMediaOwnership(ctx context.Context, tx pgx.Tx, userID uuid.UUID, mediaIDs []uuid.UUID) error {
	const query = `
		SELECT count(DISTINCT id) FROM media WHERE id = ANY($1::uuid[]) AND author_id = $2
	`

	owned := uniqueIDs(mediaIDs)

	var count int64
	if err := tx.QueryRow(ctx, query, owned, userID).Scan(&count); err != nil {
		return fmt.Errorf("check media ownership: %w", err)
	}
	if int(count) != len(owned) {
		return models.ErrPostValidation
	}

	return nil
}

func (r *Repository) checkCoverMedia(ctx context.Context, tx pgx.Tx, authorID, mediaID uuid.UUID) error {
	const query = `SELECT media_type FROM media WHERE id = $1 AND author_id = $2`

	var mediaType string
	err := tx.QueryRow(ctx, query, mediaID, authorID).Scan(&mediaType)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrPostValidation
	}
	if err != nil {
		return fmt.Errorf("check cover media: %w", err)
	}

	if mediaType != string(models.MediaTypeImage) {
		return models.ErrPostValidation
	}

	return nil
}

func (r *Repository) insertPostBlocks(ctx context.Context, tx pgx.Tx, postID uuid.UUID, mediaIDs []uuid.UUID) error {
	const query = `
		INSERT INTO post_block (post_id, media_id, position)
		SELECT $1, t.id, t.ord - 1
		FROM unnest($2::uuid[]) WITH ORDINALITY AS t(id, ord)
	`

	if _, err := tx.Exec(ctx, query, postID, mediaIDs); err != nil {
		err = postgres.ParseError(err)
		if errors.Is(err, postgres.ErrFKViolation) || errors.Is(err, postgres.ErrCheckViolation) {
			return models.ErrPostValidation
		}
		return fmt.Errorf("insert post blocks: %w", err)
	}

	return nil
}

func (r *Repository) selectPostMediaIDs(ctx context.Context, tx pgx.Tx, postID uuid.UUID) ([]uuid.UUID, error) {
	const query = `SELECT DISTINCT media_id FROM post_block WHERE post_id = $1`

	rows, err := tx.Query(ctx, query, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return ids, nil
}

func (r *Repository) deleteDetachedMedia(ctx context.Context, tx pgx.Tx, userID uuid.UUID, mediaIDs []uuid.UUID) ([]string, error) {
	const query = `
		DELETE FROM media m
		WHERE m.id = ANY($1::uuid[]) AND m.author_id = $2
			AND NOT EXISTS (SELECT 1 FROM post_block pb WHERE pb.media_id = m.id)
		RETURNING m.media_key
	`

	if len(mediaIDs) == 0 {
		return []string{}, nil
	}

	rows, err := tx.Query(ctx, query, mediaIDs, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := make([]string, 0, len(mediaIDs))
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return keys, nil
}

func (r *Repository) getPostAttachments(ctx context.Context, postID uuid.UUID) ([]*dto.Attachment, error) {
	const query = `
		SELECT m.id, m.media_type, m.mime_type, m.filename, m.size_bytes
		FROM post_block pb
		JOIN media m ON m.id = pb.media_id
		WHERE pb.post_id = $1
		ORDER BY pb.position
	`

	rows, err := r.pool.Query(ctx, query, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	attachments := make([]*dto.Attachment, 0)
	for rows.Next() {
		attachment := &dto.Attachment{}
		var mediaType string
		if err := rows.Scan(
			&attachment.ID,
			&mediaType,
			&attachment.MimeType,
			&attachment.Name,
			&attachment.SizeBytes,
		); err != nil {
			return nil, err
		}
		attachment.MediaType = models.MediaType(mediaType)
		attachments = append(attachments, attachment)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return attachments, nil
}

func (r *Repository) CreateMedia(ctx context.Context, m models.Media) (models.Media, error) {
	const query = `
		INSERT INTO media (author_id, media_type, mime_type, media_key, filename, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at, updated_at
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "create media"),
		slog.String("authorID", m.AuthorID.String()),
	)

	err := r.pool.QueryRow(ctx, query,
		m.AuthorID,
		string(m.MediaType),
		m.MimeType,
		m.MediaKey,
		m.Filename,
		m.SizeBytes,
	).Scan(&m.ID, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		err = postgres.ParseError(err)
		if errors.Is(err, postgres.ErrFKViolation) {
			return models.Media{}, models.ErrInvalidAuthorID
		}
		return models.Media{}, fmt.Errorf("create media error: %w", err)
	}

	return m, nil
}

func (r *Repository) CountPendingMedia(ctx context.Context, authorID uuid.UUID) (int64, error) {
	const query = `
		SELECT count(*)
		FROM media m
		WHERE m.author_id = $1
			AND NOT EXISTS (SELECT 1 FROM post_block pb WHERE pb.media_id = m.id)
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "count pending media"),
		slog.String("authorID", authorID.String()),
	)

	var count int64
	if err := r.pool.QueryRow(ctx, query, authorID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count pending media error: %w", err)
	}

	return count, nil
}

func (r *Repository) GetMediaForAccess(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, mediaID uuid.UUID) (models.Media, error) {
	query := `
		SELECT m.id, m.author_id, m.media_type, m.mime_type, m.media_key, m.filename, m.size_bytes
		FROM media m
		WHERE m.id = $1
			AND (
				m.author_id = $2
				OR EXISTS (
					SELECT 1
					FROM post_block pb
					JOIN post p ON p.id = pb.post_id
					LEFT JOIN post_access pa ON pa.post_id = p.id
					LEFT JOIN LATERAL (
						SELECT pas.starts_at, pas.subscription_type_id
						FROM post_access_stage pas
						WHERE pas.post_id = p.id AND pas.starts_at <= now()
						ORDER BY pas.starts_at DESC
						LIMIT 1
					) active_stage ON TRUE
					WHERE pb.media_id = m.id
						AND p.status = 'published'
						AND ` + livePostExpr + `
						AND ` + visibleExpr(2, 3) + `
				)
				OR EXISTS (
					SELECT 1
					FROM post p
					WHERE p.cover_media_id = m.id
						AND p.status = 'published'
						AND ` + livePostExpr + `
				)
			)
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get media for access"),
		slog.String("mediaID", mediaID.String()),
		slog.String("userID", uid(userID)),
	)

	var (
		media     models.Media
		mediaType string
	)
	err := r.pool.QueryRow(ctx, query, mediaID, userID, tiers).Scan(
		&media.ID,
		&media.AuthorID,
		&mediaType,
		&media.MimeType,
		&media.MediaKey,
		&media.Filename,
		&media.SizeBytes,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.Media{}, models.ErrMediaNotFound
		}
		return models.Media{}, fmt.Errorf("get media error: %w", err)
	}

	media.MediaType = models.MediaType(mediaType)

	return media, nil
}
