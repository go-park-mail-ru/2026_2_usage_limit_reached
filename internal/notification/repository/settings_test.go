package repository

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestSettingsRepositoryDefaultAndFullRow(t *testing.T) {
	recipient := uuid.New()
	columns := []string{"new_posts_enabled", "new_posts_scope", "comments_enabled", "comments_on_my_posts",
		"comments_replies_to_me", "likes_on_my_posts", "likes_on_my_comments", "new_subscribers_enabled", "donations_enabled"}
	for _, tc := range []struct {
		name string
		rows *pgxmock.Rows
		want *models.Settings
	}{
		{"no row", pgxmock.NewRows(columns), models.DefaultSettings()},
		{"full row", pgxmock.NewRows(columns).AddRow(false, "all", false, false, false, false, false, false, false),
			&models.Settings{NewPostsScope: models.NewPostsScopeAll}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testutils.SetupPgxMock(t)
			repo := &Repository{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			pool.ExpectQuery(`SELECT new_posts_enabled`).WithArgs(recipient).WillReturnRows(tc.rows)
			got, err := repo.GetSettings(context.Background(), recipient)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestSettingsRepositorySavePreservesDisabledNestedValues(t *testing.T) {
	pool := testutils.SetupPgxMock(t)
	repo := &Repository{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	recipient := uuid.New()
	settings := models.DefaultSettings()
	settings.CommentsEnabled = false
	settings.CommentsOnMyPosts = true
	settings.CommentsRepliesToMe = false
	settings.NewPostsEnabled = false
	settings.NewPostsScope = models.NewPostsScopeAll
	pool.ExpectExec(`INSERT INTO notification_settings`).WithArgs(recipient, false, "all", false, true,
		false, true, true, true, true).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	require.NoError(t, repo.SaveSettings(context.Background(), recipient, settings))
	require.NoError(t, pool.ExpectationsWereMet())
}
