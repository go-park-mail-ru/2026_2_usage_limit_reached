package repository

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestGetAuthorIncomeRepository(t *testing.T) {
	bucketDate := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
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
			return pgxmock.NewRows(columns).AddRow(bucketDate, int64(970), int64(1000), int64(940))
		}, nil, nil, 1},
		{"database error", nil, errRepoTestDB, errRepoTestDB, 0},
		{"row error", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow(bucketDate, int64(0), int64(0), int64(0)).RowError(0, errRepoTestDB)
		}, nil, errRepoTestDB, 0},
		{"scan error", func() *pgxmock.Rows {
			return pgxmock.NewRows(columns).AddRow(bucketDate, "bad amount", int64(0), int64(0))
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
			case tt.wantBuckets == -1:
				require.ErrorContains(t, err, "scan")
			default:
				require.NoError(t, err)
				require.Len(t, result.Buckets, tt.wantBuckets)
				if tt.wantBuckets == 1 {
					require.Equal(t, bucketDate, result.Buckets[0].Date)
					require.EqualValues(t, 1940, result.Buckets[0].DonationsMinor)
					require.EqualValues(t, 1000, result.Buckets[0].PostDonationsMinor)
					require.EqualValues(t, 940, result.Buckets[0].ProfileDonationsMinor)
				}
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

const donationsByIDsPattern = `SELECT d.post_id, SUM.*paid_at >= \$2 AND po.paid_at < \$3.*AND d.post_id = ANY\(\$4::uuid\[\]\).*GROUP BY d.post_id`
const subscribersByIDsPattern = `WITH first_subscriptions AS .*SELECT DISTINCT ON \(s.user_id\).*SELECT post_id, COUNT.*WHERE post_id = ANY\(\$2::uuid\[\]\) AND started_at >= \$3 AND started_at < \$4.*GROUP BY post_id`

func TestPostStatisticsByIDsRepository(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", empty), func(t *testing.T) {
			repo, pool := newRepository(t)
			first, second, third := uuid.New(), uuid.New(), uuid.New()
			req := dto.PostStatisticsRequest{AuthorID: repoTestAuthorID, From: repoTestTime, To: repoTestTime.AddDate(0, 0, 1), PostIDs: []uuid.UUID{third, first, second}}
			donations := pgxmock.NewRows([]string{"post_id", "amount_minor"})
			subscribers := pgxmock.NewRows([]string{"post_id", "count"})
			if empty {
				req.PostIDs = nil
			} else {
				donations.AddRow(first, int64(9700))
				subscribers.AddRow(second, int64(3))
			}
			pool.ExpectQuery(donationsByIDsPattern).WithArgs(req.AuthorID, req.From, req.To, req.PostIDs).WillReturnRows(donations).RowsWillBeClosed()
			pool.ExpectQuery(subscribersByIDsPattern).WithArgs(req.AuthorID, req.PostIDs, req.From, req.To).WillReturnRows(subscribers).RowsWillBeClosed()
			got, err := repo.GetPostStatisticsByIDs(context.Background(), req)
			require.NoError(t, err)
			if empty {
				require.Empty(t, got)
				return
			}
			amount, count, zero := int64(9700), int64(3), int64(0)
			require.Equal(t, []dto.PostStatistics{
				{PostID: third, DonationsMinor: &zero, NewSubscribersCount: &zero},
				{PostID: first, DonationsMinor: &amount, NewSubscribersCount: &zero},
				{PostID: second, DonationsMinor: &zero, NewSubscribersCount: &count},
			}, got)
		})
	}
}

type statisticsRepositoryMethod struct {
	sort, query, secondaryQuery string
	call                        func(*MonetizationRepository, context.Context, dto.PostStatisticsRequest, int) ([]dto.PostStatistics, error)
}

func statisticsRepositoryMethods() []statisticsRepositoryMethod {
	methods := make([]statisticsRepositoryMethod, 0, 4)
	for _, order := range []string{"desc", "asc"} {
		comparison := "<"
		if order == "asc" {
			comparison = ">"
		}
		page := `.*COALESCE\(t.value, 0\) AS value FROM author_post p LEFT JOIN totals t ON t.post_id = p.post_id WHERE p.author_id = \$1` +
			`.*WHERE \$4::bigint IS NULL OR value ` + comparison + ` \$4 OR \(value = \$4 AND post_id < \$5::uuid\)` +
			regexp.QuoteMeta(" ORDER BY value "+strings.ToUpper(order)+", post_id DESC LIMIT $6")
		methods = append(methods, statisticsRepositoryMethod{
			sort:           "donations_" + order,
			query:          `WITH totals.*paid_at >= \$2 AND po.paid_at < \$3.*NOT EXISTS .*refund.*GROUP BY d.post_id` + page,
			secondaryQuery: subscribersByIDsPattern,
			call:           (*MonetizationRepository).GetPostStatisticsByDonations,
		}, statisticsRepositoryMethod{
			sort:           "subscribers_" + order,
			query:          `WITH first_subscriptions AS .*SELECT DISTINCT ON \(s.user_id\).*ORDER BY s.user_id, started_at, sp.payment_order_id.*WHERE post_id IS NOT NULL AND started_at >= \$2 AND started_at < \$3.*GROUP BY post_id` + page,
			secondaryQuery: donationsByIDsPattern,
			call:           (*MonetizationRepository).GetPostStatisticsBySubscribers,
		})
	}
	return methods
}

func TestPostStatisticsFinancialRepository(t *testing.T) {
	for _, method := range statisticsRepositoryMethods() {
		for _, size := range []int{0, 2} {
			for _, cursorValue := range []int64{-1, 0, 10} {
				t.Run(fmt.Sprintf("%s/size=%d/cursor=%d", method.sort, size, cursorValue), func(t *testing.T) {
					repo, pool := newRepository(t)
					req := dto.PostStatisticsRequest{AuthorID: repoTestAuthorID, From: repoTestTime, To: repoTestTime.AddDate(0, 0, 1), Sort: method.sort, PostIDs: []uuid.UUID{uuid.New()}}
					var value *int64
					var id *uuid.UUID
					if cursorValue >= 0 {
						v, p := cursorValue, uuid.New()
						value, id = &v, &p
						req.After = &dto.PostStatisticsCursor{PostID: p, Value: v}
					}
					first, second := uuid.New(), uuid.New()
					primary := int64(3)
					if cursorValue == 0 {
						primary = 0
					}
					rows := pgxmock.NewRows([]string{"post_id", "value"})
					if size > 0 {
						rows.AddRow(first, primary).AddRow(second, primary)
					}
					pool.ExpectQuery(method.query).WithArgs(req.AuthorID, req.From, req.To, value, id, 21).WillReturnRows(rows).RowsWillBeClosed()
					if size > 0 {
						extra := pool.ExpectQuery(method.secondaryQuery)
						postIDs := []uuid.UUID{first, second}
						if strings.HasPrefix(method.sort, "donations_") {
							extra.WithArgs(req.AuthorID, postIDs, req.From, req.To)
						} else {
							extra.WithArgs(req.AuthorID, req.From, req.To, postIDs)
						}
						extra.WillReturnRows(pgxmock.NewRows([]string{"post_id", "value"}).AddRow(second, int64(9700))).RowsWillBeClosed()
					}
					got, err := method.call(repo, context.Background(), req, 21)
					require.NoError(t, err)
					require.Len(t, got, size)
					if size == 0 {
						return
					}
					zero, amount := int64(0), int64(9700)
					expected := []dto.PostStatistics{{PostID: first, DonationsMinor: &zero, NewSubscribersCount: &primary}, {PostID: second, DonationsMinor: &amount, NewSubscribersCount: &primary}}
					if strings.HasPrefix(method.sort, "donations_") {
						expected = []dto.PostStatistics{{PostID: first, DonationsMinor: &primary, NewSubscribersCount: &zero}, {PostID: second, DonationsMinor: &primary, NewSubscribersCount: &amount}}
					}
					require.Equal(t, expected, got)
				})
			}
		}
	}
}

func expectStatisticsQueryFailure(expect *pgxmock.ExpectedQuery, failure string, postID uuid.UUID) {
	switch failure {
	case "query":
		expect.WillReturnError(errRepoTestDB)
	case "scan":
		expect.WillReturnRows(pgxmock.NewRows([]string{"post_id", "value"}).AddRow(postID, "invalid number")).RowsWillBeClosed()
	case "rows":
		expect.WillReturnRows(pgxmock.NewRows([]string{"post_id", "value"}).AddRow(postID, int64(3)).RowError(0, errRepoTestDB)).RowsWillBeClosed()
	}
}

func TestPostStatisticsFinancialRepositoryErrors(t *testing.T) {
	for _, method := range statisticsRepositoryMethods() {
		for _, stage := range []string{"primary", "secondary"} {
			for _, failure := range []string{"query", "scan", "rows"} {
				t.Run(method.sort+"/"+stage+"/"+failure, func(t *testing.T) {
					repo, pool := newRepository(t)
					postID := uuid.New()
					req := dto.PostStatisticsRequest{AuthorID: repoTestAuthorID, From: repoTestTime, To: repoTestTime.AddDate(0, 0, 1), Sort: method.sort}
					primary := pool.ExpectQuery(method.query).WithArgs(req.AuthorID, req.From, req.To, (*int64)(nil), (*uuid.UUID)(nil), 21)
					failed := primary
					if stage == "secondary" {
						primary.WillReturnRows(pgxmock.NewRows([]string{"post_id", "value"}).AddRow(postID, int64(3))).RowsWillBeClosed()
						failed = pool.ExpectQuery(method.secondaryQuery)
						if strings.HasPrefix(method.sort, "donations_") {
							failed.WithArgs(req.AuthorID, []uuid.UUID{postID}, req.From, req.To)
						} else {
							failed.WithArgs(req.AuthorID, req.From, req.To, []uuid.UUID{postID})
						}
					}
					expectStatisticsQueryFailure(failed, failure, postID)
					got, err := method.call(repo, context.Background(), req, 21)
					require.Nil(t, got)
					if failure == "scan" {
						require.ErrorContains(t, err, "scan")
					} else {
						require.ErrorIs(t, err, errRepoTestDB)
					}
				})
			}
		}
	}
}

func TestPostStatisticsByIDsRepositoryErrors(t *testing.T) {
	for _, stage := range []string{"donations", "subscribers"} {
		for _, failure := range []string{"query", "scan", "rows"} {
			t.Run(stage+"/"+failure, func(t *testing.T) {
				repo, pool := newRepository(t)
				postID := uuid.New()
				req := dto.PostStatisticsRequest{AuthorID: repoTestAuthorID, From: repoTestTime, To: repoTestTime.AddDate(0, 0, 1), PostIDs: []uuid.UUID{postID}}
				failed := pool.ExpectQuery(donationsByIDsPattern).WithArgs(req.AuthorID, req.From, req.To, req.PostIDs)
				if stage == "subscribers" {
					failed.WillReturnRows(pgxmock.NewRows([]string{"post_id", "value"}).AddRow(postID, int64(9700))).RowsWillBeClosed()
					failed = pool.ExpectQuery(subscribersByIDsPattern).WithArgs(req.AuthorID, req.PostIDs, req.From, req.To)
				}
				expectStatisticsQueryFailure(failed, failure, postID)
				got, err := repo.GetPostStatisticsByIDs(context.Background(), req)
				require.Nil(t, got)
				if failure == "scan" {
					require.ErrorContains(t, err, "scan")
				} else {
					require.ErrorIs(t, err, errRepoTestDB)
				}
			})
		}
	}
}

func TestRegisterAuthorPost(t *testing.T) {
	repo, pool := newRepository(t)
	authorID, postID := uuid.New(), uuid.New()
	const query = `INSERT INTO author_post .*ON CONFLICT \(post_id\) DO NOTHING`
	for _, result := range []string{"INSERT 0 1", "INSERT 0 0"} {
		pool.ExpectExec(query).WithArgs(authorID, postID).WillReturnResult(pgxmock.NewResult(result, 0))
		require.NoError(t, repo.RegisterAuthorPost(t.Context(), authorID, postID))
	}
	pool.ExpectExec(query).WithArgs(authorID, postID).WillReturnError(errRepoTestDB)
	require.ErrorIs(t, repo.RegisterAuthorPost(t.Context(), authorID, postID), errRepoTestDB)
}
