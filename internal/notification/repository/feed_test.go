package repository

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestListNotificationsUsesOneSnapshot(t *testing.T) {
	pool := testutils.SetupPgxMock(t)
	repo := &Repository{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	owner := uuid.New()
	types := []string{"comment_created", "comment_replied"}

	pool.ExpectBeginTx(pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	pool.ExpectQuery(`SELECT count\(\*\)`).
		WithArgs(owner, types).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3)))

	columns := []string{
		"id",
		"type",
		"created_at",
		"read_at",
		"actor_id",
		"post_id",
		"comment_id",
		"tier_name",
		"amount_minor",
		"currency",
		"is_anonymous",
	}
	pool.ExpectQuery(`SELECT n\.id`).
		WithArgs(owner, types, true, nil, nil, 21).
		WillReturnRows(pgxmock.NewRows(columns))
	pool.ExpectCommit()
	pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)

	items, count, err := repo.ListNotifications(
		context.Background(),
		dto.FeedRequest{
			RecipientID: owner,
			Status:      "unread",
			Category:    "comments",
		},
		types,
		21,
	)

	require.NoError(t, err)
	require.Empty(t, items)
	require.EqualValues(t, 3, count)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMarkReadConcurrentPostgres(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NOTIFICATION_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := "notification_test_" + uuid.New().String()[:8]
	_, err = admin.Exec(ctx, `CREATE SCHEMA `+schema)
	require.NoError(t, err)
	defer func() { _, _ = admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`) }()
	config, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, `CREATE TABLE notification (
		id UUID PRIMARY KEY, recipient_id UUID NOT NULL, type TEXT NOT NULL, read_at TIMESTAMPTZ
	)`)
	require.NoError(t, err)
	repo := &Repository{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	for i := 0; i < 20; i++ {
		owner := uuid.New()
		id := uuid.New()
		_, err := pool.Exec(ctx, `INSERT INTO notification (id, recipient_id, type) VALUES ($1, $2, 'comment_created')`, id, owner)
		require.NoError(t, err)
		singleStart := make(chan struct{})
		singleResults := make(chan *models.MarkReadResult, 2)
		singleErrors := make(chan error, 2)
		for j := 0; j < 2; j++ {
			go func() {
				<-singleStart
				result, err := repo.MarkRead(ctx, owner, id, nil)
				singleResults <- result
				singleErrors <- err
			}()
		}
		close(singleStart)
		firstRead := <-singleResults
		secondRead := <-singleResults
		require.NoError(t, <-singleErrors)
		require.NoError(t, <-singleErrors)
		require.Equal(t, firstRead.ReadAt, secondRead.ReadAt)
		_, err = pool.Exec(ctx, `UPDATE notification SET read_at = NULL WHERE id = $1`, id)
		require.NoError(t, err)
		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, err := repo.MarkRead(ctx, owner, id, nil)
			errs <- err
		}()
		go func() {
			defer wg.Done()
			<-start
			result, err := repo.MarkAllRead(ctx, owner, nil)
			if err == nil && (result.MarkedCount < 0 || result.MarkedCount > 1) {
				err = errors.New("unexpected marked count")
			}
			errs <- err
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		first, err := repo.MarkRead(ctx, owner, id, nil)
		require.NoError(t, err)
		second, err := repo.MarkRead(ctx, owner, id, nil)
		require.NoError(t, err)
		require.Equal(t, first.ReadAt, second.ReadAt)
		require.Zero(t, second.UnreadCount)
		_, err = repo.MarkRead(ctx, uuid.New(), id, nil)
		require.ErrorIs(t, err, models.ErrNotificationNotFound)
	}

	owner := uuid.New()
	comment := uuid.New()
	like := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO notification (id, recipient_id, type) VALUES ($1, $3, 'comment_created'), ($2, $3, 'post_liked')`, comment, like, owner)
	require.NoError(t, err)
	result, err := repo.MarkAllRead(ctx, owner, []string{"comment_created", "comment_replied"})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.MarkedCount)
	require.Zero(t, result.UnreadCount)
	count, err := repo.CountUnread(ctx, owner, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	result, err = repo.MarkAllRead(ctx, owner, []string{"comment_created", "comment_replied"})
	require.NoError(t, err)
	require.Zero(t, result.MarkedCount)
}
