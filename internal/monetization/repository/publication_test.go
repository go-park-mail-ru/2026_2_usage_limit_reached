package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestResolvePublicationAudienceBatches(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "all batches", true: "send error"}[fail], func(t *testing.T) {
			repo, pool := newRepository(t)
			author, publishedAt := uuid.New(), time.Now()
			rows := pgxmock.NewRows([]string{"user_id", "accessible"})
			for range publication.AudienceBatchSize + 1 {
				rows.AddRow(uuid.New(), true)
			}
			pool.ExpectQuery("WITH tier_prices AS").WithArgs(author, publishedAt, (*uuid.UUID)(nil)).WillReturnRows(rows).RowsWillBeClosed()
			sendErr := errors.New("send failed")
			var sizes []int
			err := repo.ResolvePublicationAudience(t.Context(), author, publishedAt, nil, func(batch []publication.AudienceRecipient) error {
				sizes = append(sizes, len(batch))
				if fail {
					return sendErr
				}
				return nil
			})
			if fail {
				require.ErrorIs(t, err, sendErr)
				require.Equal(t, []int{publication.AudienceBatchSize}, sizes)
			} else {
				require.NoError(t, err)
				require.Equal(t, []int{publication.AudienceBatchSize, 1}, sizes)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
