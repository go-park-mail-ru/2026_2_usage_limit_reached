package repository

import (
	"context"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestRepository_GetNotificationPostCandidates(t *testing.T) {
	t.Parallel()

	pool := testutils.SetupPgxMock(t)
	repo := &Repository{pool: pool, logger: testutils.SetupLogger()}

	authorID := uuid.New()
	postID := uuid.New()
	tierID := uuid.New()
	ids := []uuid.UUID{postID}

	pool.ExpectQuery(`SELECT\s+p\.id,\s+p\.title`).
		WithArgs(ids).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "title", "author_id", "status", "live", "required_tier_id",
		}).AddRow(postID, "Post", authorID, "published", true, &tierID))

	got, err := repo.GetNotificationPostCandidates(context.Background(), ids)

	require.NoError(t, err)
	require.Equal(t, []*models.NotificationPostCandidate{{
		ID:             postID,
		Title:          "Post",
		AuthorID:       authorID,
		Status:         "published",
		Live:           true,
		RequiredTierID: &tierID,
	}}, got)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestRepository_GetNotificationPostCandidates_EmptyIDs(t *testing.T) {
	t.Parallel()

	pool := testutils.SetupPgxMock(t)
	repo := &Repository{pool: pool, logger: testutils.SetupLogger()}

	got, err := repo.GetNotificationPostCandidates(context.Background(), nil)

	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, pool.ExpectationsWereMet())
}
