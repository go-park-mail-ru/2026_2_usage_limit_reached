package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestGetAuthorIncomeRepository(t *testing.T) {
	bucketDate := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	req := dto.AuthorStatisticsRequest{AuthorID: repoTestAuthorID, AuthorCreatedAt: repoTestTime.AddDate(0, 0, 1), From: repoTestTime, To: repoTestTime.AddDate(0, 0, 2), Timezone: "UTC"}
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

func TestSubscriberStatisticsRepository(t *testing.T) {
	repo, pool := newRepository(t)
	req := dto.AuthorStatisticsRequest{AuthorID: repoTestAuthorID, From: repoTestTime, To: repoTestTime.AddDate(0, 0, 2), Timezone: "UTC"}
	args := []any{req.AuthorID, req.From, req.To, req.Timezone, "day", req.AuthorCreatedAt}
	id := uuid.New()
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead}
	rows := pgxmock.NewRows([]string{"tier_id", "bucket", "change"}).
		AddRow(id, nil, int64(4)).
		AddRow(id, &req.From, int64(-2))
	pool.ExpectBeginTx(opts)
	pool.ExpectQuery("WITH periods AS").WithArgs(args...).WillReturnRows(rows).RowsWillBeClosed()
	pool.ExpectQuery("WITH first_subscriptions AS").WithArgs(req.AuthorID, req.From, req.To).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
	pool.ExpectQuery("WHERE st.id = ANY").WithArgs([]uuid.UUID{id}).WillReturnRows(pgxmock.NewRows([]string{
		"id", "author_id", "name", "description", "amount_minor", "currency", "retired_at", "created_at", "updated_at",
	}).AddRow(id, req.AuthorID, "A", "A", int64(100), "RUB", &req.From, req.From, req.From))
	repoExpectCommit(pool)
	changes, tiers, count, err := repo.GetAuthorSubscribersStatistics(t.Context(), req, "day")
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Equal(t, "A", tiers[id].Name)
	require.Equal(t, []dto.SubscriberChange{
		{TierID: id, Change: 4}, {TierID: id, Date: &req.From, Change: -2},
	}, changes)

	pool.ExpectBeginTx(opts)
	pool.ExpectQuery("WITH periods AS").WithArgs(args...).WillReturnRows(pgxmock.NewRows([]string{"tier_id", "bucket", "change"}))
	pool.ExpectQuery("WITH first_subscriptions AS").WithArgs(req.AuthorID, req.From, req.To).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
	repoExpectCommit(pool)
	changes, tiers, count, err = repo.GetAuthorSubscribersStatistics(t.Context(), req, "day")
	require.NoError(t, err)
	require.Empty(t, changes)
	require.Empty(t, tiers)
	require.EqualValues(t, 1, count)

	pool.ExpectBeginTx(opts)
	pool.ExpectQuery("WITH periods AS").WithArgs(args...).WillReturnRows(
		pgxmock.NewRows([]string{"tier_id", "bucket", "change"}).AddRow(id, nil, "invalid"),
	).RowsWillBeClosed()
	repoExpectRollback(pool)
	_, _, _, err = repo.GetAuthorSubscribersStatistics(t.Context(), req, "day")
	require.ErrorContains(t, err, "get subscriber changes: scan")

	pool.ExpectBeginTx(opts)
	pool.ExpectQuery("WITH periods AS").WithArgs(args...).WillReturnRows(
		pgxmock.NewRows([]string{"tier_id", "bucket", "change"}).AddRow(id, nil, int64(4)).RowError(1, errRepoTestDB),
	).RowsWillBeClosed()
	repoExpectRollback(pool)
	_, _, _, err = repo.GetAuthorSubscribersStatistics(t.Context(), req, "day")
	require.ErrorIs(t, err, errRepoTestDB)
	require.ErrorContains(t, err, "get subscriber changes: rows")

	pool.ExpectBeginTx(opts)
	pool.ExpectQuery("WITH periods AS").WithArgs(args...).WillReturnError(errRepoTestDB)
	repoExpectRollback(pool)
	_, _, _, err = repo.GetAuthorSubscribersStatistics(t.Context(), req, "day")
	require.ErrorIs(t, err, errRepoTestDB)
	require.NoError(t, pool.ExpectationsWereMet())
}

func statisticsPostgres(t *testing.T) (*MonetizationRepository, func(string, ...any), pgx.Tx) {
	t.Helper()
	dsn := os.Getenv("POSTY_STATISTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("POSTY_STATISTICS_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	tx, err := conn.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tx.Rollback(context.Background())) })

	exec := func(query string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, query, args...)
		require.NoError(t, err)
	}
	schema := pgx.Identifier{"statistics_" + uuid.NewString()}.Sanitize()
	exec("CREATE SCHEMA " + schema)
	exec("SET LOCAL search_path TO " + schema + ", public")
	files, err := filepath.Glob("../../../database/migrations/*.up.sql")
	require.NoError(t, err)
	for _, path := range files {
		sql, err := os.ReadFile(path)
		require.NoError(t, err)
		exec(string(sql))
	}
	return &MonetizationRepository{pool: conn}, exec, tx
}

func TestSubscriberStatisticsPostgres(t *testing.T) {
	ctx := t.Context()
	_, exec, tx := statisticsPostgres(t)
	author, reader, sub := uuid.New(), uuid.New(), uuid.New()
	a, b := uuid.New(), uuid.New()
	exec(`INSERT INTO "user"(id,username,nickname,email,password_hash) VALUES
		($1,'author','author','author@example.test','test'), ($2,'reader','reader','reader@example.test','test')`, author, reader)
	exec(`INSERT INTO author(id,bio,category,created_at) VALUES ($1,'test','Другое','2020-01-01')`, author)
	exec(`INSERT INTO subscription_type(id,author_id,name,description) VALUES ($1,$3,'A','tier'), ($2,$3,'B','tier')`, a, b, author)
	exec(`INSERT INTO billing_plan(id,subscription_type_id,interval_unit,interval_count,amount_minor,currency)
		VALUES ($1,$1,'day',30,10000,'RUB'), ($2,$2,'day',30,20000,'RUB')`, a, b)
	exec(`INSERT INTO subscription(id,user_id,billing_plan_id,status,started_at) VALUES ($1,$2,$3,'active','2025-12-01')`, sub, reader, b)
	period := func(plan uuid.UUID, start, activated, revoked string) {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO payment_order(id,payer_id,request_key,purpose,origin,expected_amount_minor,currency,provider,
			provider_payment_id,status,provider_status,charged_amount_minor,charged_currency,completed_at,paid_at)
			VALUES ($1,$2,$3,'subscription_period','manual',10000,'RUB','yookassa',$3,'paid','succeeded',10000,'RUB',$4::text::timestamptz,$4::text::timestamptz)`,
			id, reader, id.String(), start)
		exec(`INSERT INTO subscription_period(payment_order_id,subscription_id,billing_plan_id,period_start,activation_processed_at,revoked_at,request_action)
			VALUES ($1,$2,$3,$4::text::timestamptz,$5::text::timestamptz,NULLIF($6,'')::timestamptz,'subscribe')`, id, sub, plan, start, activated, revoked)
	}
	// Активация после окончания оплаченного периода не даёт доступа.
	period(a, "2025-09-01 00:00Z", "2025-11-01 00:00Z", "2025-11-02 00:00Z")
	period(a, "2025-12-01 00:00Z", "2025-12-01 00:00Z", "2025-12-31 00:00Z")
	period(a, "2025-12-31 00:00Z", "2025-12-31 00:00Z", "2026-01-01 21:00Z")
	period(b, "2026-01-01 00:00Z", "2026-01-01 21:00Z", "2026-01-02 21:00Z")
	period(b, "2026-01-03 00:00Z", "2026-01-03 00:00Z", "2026-01-03 04:00Z")
	period(b, "2026-01-03 21:00Z", "2026-01-03 21:00Z", "")
	exec("UPDATE subscription_type SET retired_at = now() WHERE id = $1", a)
	req := dto.AuthorStatisticsRequest{AuthorID: author, AuthorCreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		From: time.Date(2025, 12, 30, 21, 0, 0, 0, time.UTC), To: time.Date(2026, 1, 3, 21, 0, 0, 0, time.UTC), Timezone: "Europe/Moscow"}
	changes, err := getSubscriberChanges(ctx, tx, req, "day")
	require.NoError(t, err)
	date := func(day string) *time.Time {
		t.Helper()
		value, err := time.Parse(time.DateOnly, day)
		require.NoError(t, err)
		return &value
	}
	require.ElementsMatch(t, []dto.SubscriberChange{
		{TierID: a, Change: 1},
		{TierID: a, Date: date("2025-12-31"), Change: 0},
		{TierID: a, Date: date("2026-01-02"), Change: -1},
		{TierID: b, Date: date("2026-01-02"), Change: 1},
		{TierID: b, Date: date("2026-01-03"), Change: -1},
	}, changes)
	count, err := getNewSubscribersCount(ctx, tx, req)
	require.NoError(t, err)
	require.Zero(t, count)
	tiers, err := getSubscriptionTiersByIDs(ctx, tx, []uuid.UUID{a, b})
	require.NoError(t, err)
	require.NotNil(t, tiers[a].ArchivedAt)
	require.Nil(t, tiers[b].ArchivedAt)
	req.From = time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)
	changes, err = getSubscriberChanges(ctx, tx, req, "day")
	require.NoError(t, err)
	require.Contains(t, changes, dto.SubscriberChange{TierID: a, Change: 1})
	require.Contains(t, changes, dto.SubscriberChange{TierID: a, Date: date("2026-01-02"), Change: -1})
	req.From = time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	changes, err = getSubscriberChanges(ctx, tx, req, "month")
	require.NoError(t, err)
	require.Contains(t, changes, dto.SubscriberChange{TierID: a, Date: date("2025-12-01"), Change: 1})
	require.Contains(t, changes, dto.SubscriberChange{TierID: a, Date: date("2026-01-01"), Change: -1})
	count, err = getNewSubscribersCount(ctx, tx, req)
	require.NoError(t, err)
	require.Zero(t, count)

	// Поздняя активация учитывается как первая подписка, но не даёт активного доступа.
	req.From = time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC)
	req.To = time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	changes, err = getSubscriberChanges(ctx, tx, req, "day")
	require.NoError(t, err)
	require.Empty(t, changes)
	count, err = getNewSubscribersCount(ctx, tx, req)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}

func TestUpdateSubscriberNickname(t *testing.T) {
	repo, pool := newRepository(t)
	const query = "UPDATE subscriber_profile SET nickname"
	for _, updated := range []int64{0, 1} {
		pool.ExpectExec(query).WithArgs(repoTestPayerID, "Марта").WillReturnResult(pgxmock.NewResult("UPDATE", updated))
		require.NoError(t, repo.UpdateSubscriberNickname(t.Context(), repoTestPayerID, "Марта"))
	}
	pool.ExpectExec(query).WithArgs(repoTestPayerID, "Марта").WillReturnError(errRepoTestDB)
	require.ErrorIs(t, repo.UpdateSubscriberNickname(t.Context(), repoTestPayerID, "Марта"), errRepoTestDB)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestActiveSubscribersPostgres(t *testing.T) {
	repo, exec, tx := statisticsPostgres(t)
	ctx := t.Context()
	var now time.Time
	require.NoError(t, tx.QueryRow(ctx, "SELECT now()").Scan(&now))
	day := func(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }
	author, low, high := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO "user"(id,username,nickname,email,password_hash) VALUES ($1,'author','author','author@example.test','test')`, author)
	exec(`INSERT INTO author(id,bio,category) VALUES ($1,'test','Другое')`, author)
	exec(`INSERT INTO subscription_type(id,author_id,name,description) VALUES ($1,$3,'A','tier'), ($2,$3,'B','tier')`, low, high, author)
	exec(`INSERT INTO billing_plan(id,subscription_type_id,interval_unit,interval_count,amount_minor,currency)
		VALUES ($1,$1,'day',30,10000,'RUB'), ($2,$2,'day',30,20000,'RUB')`, low, high)
	reader := func(n byte, name string, tier uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.UUID{n}
		username := fmt.Sprintf("reader%d", n)
		exec(`INSERT INTO "user"(id,username,nickname,email,password_hash) VALUES ($1,$2,$3,$4,'test')`, id, username, name, username+"@example.test")
		exec(`INSERT INTO subscriber_profile(user_id, username, nickname) VALUES ($1,$2,$3)`, id, username, name)
		exec(`INSERT INTO subscription(id,user_id,billing_plan_id,status,started_at) VALUES ($1,$1,$2,'active',$3)`, id, tier, day(100))
		return id
	}
	paidOrder := func(user uuid.UUID, origin string, paidAt time.Time) uuid.UUID {
		t.Helper()
		order := uuid.New()
		exec(`INSERT INTO payment_order(id,payer_id,request_key,purpose,origin,expected_amount_minor,currency,provider,
			provider_payment_id,status,provider_status,charged_amount_minor,charged_currency,completed_at,paid_at)
			VALUES ($1,$2,$3,'subscription_period',$5,10000,'RUB','yookassa',$3,'paid','succeeded',10000,'RUB',$4,$4)`,
			order, user, order.String(), paidAt, origin)
		return order
	}
	period := func(user, tier uuid.UUID, action string, start, activated time.Time, revoked *time.Time) {
		t.Helper()
		origin := "manual"
		var previousTier *uuid.UUID
		switch action {
		case "upgrade":
			previousTier = &low
		case "":
			origin = "auto_renewal"
		}
		order := paidOrder(user, origin, activated)
		exec(`INSERT INTO subscription_period(payment_order_id,subscription_id,billing_plan_id,period_start,
			activation_processed_at,revoked_at,request_action,expected_current_tier_id)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8)`, order, user, tier, start, activated, revoked, action, previousTier)
	}
	// Оплата уже прошла, но доступ ещё не активирован.
	pending := reader(8, "Pending", low)
	order := paidOrder(pending, "manual", day(1))
	exec(`INSERT INTO subscription_period(payment_order_id,subscription_id,billing_plan_id,period_start,request_action)
			VALUES ($1,$2,$3,$4,'subscribe')`, order, pending, low, day(1))
	req := dto.AuthorStatisticsRequest{AuthorID: author, AuthorCreatedAt: day(100), From: day(2), To: now, Timezone: "UTC"}
	count, err := getNewSubscribersCount(ctx, tx, req)
	require.NoError(t, err)
	require.Zero(t, count)
	changes, err := getSubscriberChanges(ctx, tx, req, "day")
	require.NoError(t, err)
	require.Empty(t, changes)

	a := reader(1, "Marta_%", high)
	b := reader(2, "Marta AB", low)
	c := reader(3, "Lena", low)
	d := reader(4, "Anna", high)
	// Задержка автопродления и последующий апгрейд сохраняют дату первой активации.
	renewed := day(10).Add(17 * time.Second)
	period(a, low, "subscribe", day(40), day(40), &renewed)
	period(a, low, "", day(10).Add(15*time.Second), renewed, new(day(5)))
	period(a, high, "upgrade", day(5), day(5), nil)
	// Вытесненный заказ обработан позже, но доступа не предоставил.
	period(a, low, "subscribe", day(41), day(2), new(day(2)))
	// Повторное оформление начинает новый срок с момента активации.
	period(b, low, "subscribe", day(60), day(60), new(day(3)))
	period(b, low, "subscribe", day(4), day(3), nil)
	period(c, low, "subscribe", day(3), day(3), nil)
	period(d, high, "subscribe", day(1), day(1), nil)
	period(reader(5, "Expired", low), low, "subscribe", day(30), day(30), nil)
	period(reader(6, "Revoked", low), low, "subscribe", day(2), day(2), &now)
	period(reader(7, "Future", low), low, "subscribe", day(-1), now, nil)
	// Без успешного subscribe дата оформления неизвестна, строку не возвращаем.
	period(pending, low, "", day(1), day(1), nil)
	exec("UPDATE subscription_type SET retired_at = now() WHERE id = $1", low)
	// Несколько оформлений одного читателя должны давать одну строку до применения LIMIT.
	matches, err := repo.GetActiveSubscribers(ctx, author, dto.ActiveSubscribersParams{Sort: "new", Query: "Marta"}, nil, 2)
	require.NoError(t, err)
	require.Len(t, matches, 2)
	require.Equal(t, b, matches[0].User.ID)
	require.True(t, matches[0].SubscribedAt.Equal(day(3)))
	require.Equal(t, a, matches[1].User.ID)

	for sort, want := range map[string][]uuid.UUID{
		"new": {d, b, c, a}, "old": {a, b, c, d}, "tier_asc": {b, c, d, a}, "tier_desc": {d, a, b, c},
	} {
		t.Run(sort, func(t *testing.T) {
			var after *dto.ActiveSubscribersCursor
			params := dto.ActiveSubscribersParams{Sort: sort}
			for _, id := range want {
				items, err := repo.GetActiveSubscribers(ctx, author, params, after, 1)
				require.NoError(t, err)
				require.Len(t, items, 1)
				item := items[0]
				require.Equal(t, id, item.User.ID)
				after = &dto.ActiveSubscribersCursor{UserID: id, SubscribedAt: item.SubscribedAt, PriceMinor: item.PriceMinor}
			}
			items, err := repo.GetActiveSubscribers(ctx, author, params, after, 1)
			require.NoError(t, err)
			require.Empty(t, items)
		})
	}
	search := func(query string) dto.ActiveSubscriber {
		t.Helper()
		items, err := repo.GetActiveSubscribers(ctx, author, dto.ActiveSubscribersParams{Query: query, Sort: "new"}, nil, 21)
		require.NoError(t, err)
		require.Len(t, items, 1)
		return items[0]
	}
	first := search("Ta_%")
	require.Equal(t, a, first.User.ID)
	require.Equal(t, high, first.Tier.ID)
	require.True(t, first.SubscribedAt.Equal(day(40)))
	second := search("ADER2")
	require.Equal(t, b, second.User.ID)
	require.Equal(t, "archived", second.Tier.Status)
	require.True(t, second.SubscribedAt.Equal(day(3)))
	items, err := repo.GetActiveSubscribers(ctx, uuid.New(), dto.ActiveSubscribersParams{Sort: "new"}, nil, 21)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestGetActiveSubscribers(t *testing.T) {
	repo, pool := newRepository(t)
	ctx := t.Context()
	params := dto.ActiveSubscribersParams{Sort: "new", Query: "a_%"}
	pattern := `%a\_\%%`
	args := []any{repoTestAuthorID, &pattern, 21}
	cols := []string{"user_id", "username", "nickname", "id", "name", "status", "subscribed_at", "amount_minor"}
	id, tier := uuid.New(), uuid.New()
	rows := pgxmock.NewRows(cols).AddRow(id, "reader", "Reader", tier, "Tier", "open", repoTestTime, int64(500))
	pool.ExpectQuery(`WITH subscribers AS .*MAX\(purchase.activation_processed_at\) AS subscribed_at.*JOIN subscription_period purchase .*GROUP BY p.user_id, st.id, bp.id.*FROM subscribers ORDER BY subscribed_at DESC, user_id ASC LIMIT`).
		WithArgs(args...).WillReturnRows(rows).RowsWillBeClosed()
	items, err := repo.GetActiveSubscribers(ctx, repoTestAuthorID, params, nil, 21)
	require.NoError(t, err)
	require.Equal(t, []dto.ActiveSubscriber{{
		User:         dto.SubscriberUser{ID: id, Username: "reader", Nickname: "Reader"},
		Tier:         dto.SubscriptionTierReference{ID: tier, Name: "Tier", Status: "open"},
		SubscribedAt: repoTestTime, PriceMinor: 500,
	}}, items)

	pool.ExpectQuery("FROM subscription s").WithArgs(args...).WillReturnError(errRepoTestDB)
	_, err = repo.GetActiveSubscribers(ctx, repoTestAuthorID, params, nil, 21)
	require.ErrorIs(t, err, errRepoTestDB)
	require.NoError(t, pool.ExpectationsWereMet())
}
