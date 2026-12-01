// Пересчитывает post.search_text тем же санитайзером, что и приложение.
package backfill

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const DefaultBatchSize = 500

type Runner struct {
	db        postgres.DB
	sanitizer *sanitizer.Sanitizer
	batchSize int
	logger    *slog.Logger
}

func NewRunner(db postgres.DB, s *sanitizer.Sanitizer, batchSize int, logger *slog.Logger) *Runner {
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}

	return &Runner{db: db, sanitizer: s, batchSize: batchSize, logger: logger}
}

type Stats struct {
	Fetched int64
	Updated int64
}

func (r *Runner) Run(ctx context.Context) (Stats, error) {
	var (
		after uuid.UUID
		stats Stats
	)

	for {
		items, err := r.fetch(ctx, after)
		if err != nil {
			return stats, err
		}
		if len(items) == 0 {
			return stats, nil
		}

		ids := make([]uuid.UUID, len(items))
		texts := make([]string, len(items))
		bodies := make([]string, len(items))

		for i, item := range items {
			text, err := r.sanitizer.PlainText(item.body)
			if err != nil {
				return stats, fmt.Errorf("backfill post %s: %w", item.id, err)
			}

			ids[i] = item.id
			texts[i] = text
			bodies[i] = item.body
		}

		updated, err := r.update(ctx, ids, texts, bodies)
		if err != nil {
			return stats, err
		}

		stats.Fetched += int64(len(items))
		stats.Updated += updated
		after = items[len(items)-1].id

		if r.logger != nil {
			r.logger.InfoContext(ctx, "backfill batch done",
				slog.Int64("fetched", stats.Fetched),
				slog.Int64("updated", stats.Updated),
				slog.String("last_id", after.String()),
			)
		}
	}
}

type postRow struct {
	id   uuid.UUID
	body string
}

func (r *Runner) fetch(ctx context.Context, after uuid.UUID) ([]postRow, error) {
	const query = `SELECT id, body FROM post WHERE id > $1 ORDER BY id LIMIT $2`

	rows, err := r.db.Query(ctx, query, after, r.batchSize)
	if err != nil {
		return nil, fmt.Errorf("select posts: %w", err)
	}
	defer rows.Close()

	items := make([]postRow, 0, r.batchSize)
	for rows.Next() {
		var item postRow
		if err := rows.Scan(&item.id, &item.body); err != nil {
			return nil, fmt.Errorf("scan post: %w", err)
		}

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("select posts: %w", err)
	}

	return items, nil
}

func (r *Runner) update(ctx context.Context, ids []uuid.UUID, texts, bodies []string) (int64, error) {
	const query = `
		UPDATE post p SET search_text = v.text
		FROM unnest($1::uuid[], $2::text[], $3::text[]) AS v(id, text, body)
		WHERE p.id = v.id AND p.body = v.body AND p.search_text IS DISTINCT FROM v.text
	`

	var affected int64

	err := pgx.BeginTxFunc(ctx, r.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL app.skip_updated_at = 'on'`); err != nil {
			return fmt.Errorf("skip updated_at: %w", err)
		}

		tag, err := tx.Exec(ctx, query, ids, texts, bodies)
		if err != nil {
			return fmt.Errorf("update search_text: %w", err)
		}

		affected = tag.RowsAffected()

		return nil
	})
	if err != nil {
		return 0, err
	}

	return affected, nil
}
