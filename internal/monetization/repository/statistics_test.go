package repository

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestGetAuthorIncomeRepository(t *testing.T) {
	req := dto.AuthorIncomeRequest{AuthorID: repoTestAuthorID, AuthorCreatedAt: repoTestTime.AddDate(0, 0, 1), From: repoTestTime, To: repoTestTime.AddDate(0, 0, 2), Timezone: "UTC"}
	columns := []string{"bucket", "subscriptions_minor", "post_donations_minor", "profile_donations_minor"}
	tests := []struct {
		name              string
		rows              func() *pgxmock.Rows
		queryErr, wantErr error
		wantBuckets       int
	}{
		{"empty history", func() *pgxmock.Rows { return pgxmock.NewRows(columns) }, nil, nil, 0},
		{"buckets", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow("2026-09-01", int64(970), int64(1000), int64(940))
		}, nil, nil, 1},
		{"donation overflow", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow("2026-09-01", int64(0), int64(math.MaxInt64), int64(1))
		}, nil, nil, -2},
		{"database error", nil, errRepoTestDB, errRepoTestDB, 0},
		{"row error", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow("2026-09-01", int64(0), int64(0), int64(0)).RowError(0, errRepoTestDB)
		}, nil, errRepoTestDB, 0},
		{"scan error", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow("2026-09-01", "bad amount", int64(0), int64(0))
		}, nil, nil, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newRepository(t)
			expect := pool.ExpectQuery("SELECT date_trunc").WithArgs(req.AuthorID, req.From, req.To, req.Timezone, "day", req.AuthorCreatedAt)
			if tt.queryErr != nil {
				expect.WillReturnError(tt.queryErr)
			} else {
				expect.WillReturnRows(tt.rows()).RowsWillBeClosed()
			}
			result, err := repo.GetAuthorIncome(context.Background(), req, "day")
			switch {
			case tt.wantErr != nil:
				require.True(t, errors.Is(err, tt.wantErr), "%v", err)
			case tt.wantBuckets == -2:
				require.ErrorContains(t, err, "overflow")
			case tt.wantBuckets == -1:
				require.ErrorContains(t, err, "scan")
			default:
				require.NoError(t, err)
				require.Len(t, result.Buckets, tt.wantBuckets)
				if tt.wantBuckets == 1 {
					require.EqualValues(t, 1940, result.Buckets[0].DonationsMinor)
					require.EqualValues(t, 1000, result.Buckets[0].PostDonationsMinor)
					require.EqualValues(t, 940, result.Buckets[0].ProfileDonationsMinor)
				}
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
