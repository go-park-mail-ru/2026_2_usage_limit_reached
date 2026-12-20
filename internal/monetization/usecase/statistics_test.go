package usecase

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase/mock_monetization_usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type incomeRepositoryStub struct {
	MonetizationRepository
	get func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error)
}

func (s incomeRepositoryStub) GetAuthorIncome(ctx context.Context, req dto.AuthorIncomeRequest, group string) (*dto.AuthorIncomeData, error) {
	return s.get(ctx, req, group)
}

func incomeTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)
	return parsed
}

func TestAuthorIncomeCalendarAndTotals(t *testing.T) {
	req := dto.AuthorIncomeRequest{
		AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2026-12-02T10:00:00Z"), From: incomeTime(t, "2026-12-01T05:00:00Z"),
		To: incomeTime(t, "2026-12-04T05:00:00Z"), Timezone: "America/New_York",
	}
	uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(_ context.Context, got dto.AuthorIncomeRequest, group string) (*dto.AuthorIncomeData, error) {
		require.Equal(t, req.AuthorID, got.AuthorID)
		require.Equal(t, req.AuthorCreatedAt, got.AuthorCreatedAt)
		require.Equal(t, req.Timezone, got.Timezone)
		require.True(t, req.From.Equal(got.From))
		require.True(t, req.To.Equal(got.To))
		require.Equal(t, "day", group)
		return &dto.AuthorIncomeData{
			Buckets: []dto.IncomeBucket{{Date: incomeTime(t, "2026-12-02T00:00:00Z"), SubscriptionsMinor: 9700, DonationsMinor: 1940, PostDonationsMinor: 1000, ProfileDonationsMinor: 940}},
		}, nil
	}}}
	ctx := t.Context()
	users := mock_monetization_usecase.NewMockIdentityClient(t)
	users.EXPECT().GetUsers(ctx, []uuid.UUID{req.AuthorID}).Return(map[uuid.UUID]*identity.UserInfo{
		req.AuthorID: {AuthorCreatedAt: &req.AuthorCreatedAt},
	}, nil).Once()
	uc.identity = users
	result, err := uc.GetAuthorIncome(ctx, req.AuthorID, statistics.PeriodParams{
		From: "2026-12-01", To: "2026-12-03", Timezone: req.Timezone,
	})
	require.NoError(t, err)
	require.Equal(t, dto.IncomePeriod{From: "2026-12-01", To: "2026-12-03"}, result.Period)
	require.Len(t, result.Points, 3)
	require.Nil(t, result.Points[0].DonationsMinor)
	require.Nil(t, result.Points[0].SubscriptionsMinor)
	require.EqualValues(t, 9700, *result.Points[1].SubscriptionsMinor)
	require.EqualValues(t, 0, *result.Points[2].DonationsMinor)
	require.EqualValues(t, 9700, *result.Totals.SubscriptionsMinor)
	require.EqualValues(t, 1940, *result.Totals.DonationsMinor)
	require.Equal(t, &dto.DonationSources{PostsMinor: 1000, ProfileMinor: 940}, result.DonationSources)
}

func TestAuthorIncomePreCreationPeriod(t *testing.T) {
	tests := []struct {
		name, from, to, createdAt, groupBy string
		pointCount                         int
	}{
		{"daily boundary", "2026-12-01T00:00:00Z", "2026-12-04T00:00:00Z", "2026-12-04T00:00:00Z", "day", 3},
		{"monthly before creation", "2026-10-15T00:00:00Z", "2026-12-19T00:00:00Z", "2026-12-20T00:00:00Z", "month", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error) {
				t.Fatal("repository must not be called for a period before author creation")
				return nil, nil
			}}}
			result, err := uc.calculateAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
				AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, tt.createdAt),
				From: incomeTime(t, tt.from), To: incomeTime(t, tt.to),
			})
			require.NoError(t, err)
			require.Equal(t, tt.groupBy, result.GroupBy)
			require.Len(t, result.Points, tt.pointCount)
			require.Equal(t, tt.from[:10], result.Points[0].From)
			require.Equal(t, incomeTime(t, tt.to).AddDate(0, 0, -1).Format(time.DateOnly), result.Points[len(result.Points)-1].To)
			require.Nil(t, result.Totals.SubscriptionsMinor)
			require.Nil(t, result.Totals.DonationsMinor)
			require.Nil(t, result.DonationSources)
			for _, point := range result.Points {
				require.Nil(t, point.SubscriptionsMinor)
				require.Nil(t, point.DonationsMinor)
			}
		})
	}
}

func TestAuthorIncomeGrouping(t *testing.T) {
	tests := []struct {
		name, from, to, timezone, group string
		points                          int
	}{
		{"31 days with fall DST", "2026-10-10T00:00:00-04:00", "2026-11-10T00:00:00-05:00", "America/New_York", "day", 31},
		{"32 days", "2026-10-10T00:00:00Z", "2026-11-11T00:00:00Z", "UTC", "month", 2},
		{"clipped months", "2026-01-31T00:00:00Z", "2026-03-03T00:00:00Z", "UTC", "day", 31},
		{"year", "2026-01-01T00:00:00Z", "2026-12-21T00:00:00Z", "UTC", "month", 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(_ context.Context, _ dto.AuthorIncomeRequest, group string) (*dto.AuthorIncomeData, error) {
				require.Equal(t, tt.group, group)
				return &dto.AuthorIncomeData{}, nil
			}}}
			loc, err := time.LoadLocation(tt.timezone)
			require.NoError(t, err)
			result, err := uc.calculateAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
				AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, tt.from).In(loc), To: incomeTime(t, tt.to).In(loc), Timezone: tt.timezone,
			})
			require.NoError(t, err)
			require.Len(t, result.Points, tt.points)
			require.EqualValues(t, 0, *result.Totals.DonationsMinor)
		})
	}
}

func TestAuthorIncomePartialMonths(t *testing.T) {
	uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(_ context.Context, got dto.AuthorIncomeRequest, group string) (*dto.AuthorIncomeData, error) {
		require.Equal(t, "month", group)
		return &dto.AuthorIncomeData{Buckets: []dto.IncomeBucket{{Date: incomeTime(t, "2026-10-01T00:00:00Z"), DonationsMinor: 100, ProfileDonationsMinor: 100}, {Date: incomeTime(t, "2026-12-01T00:00:00Z"), DonationsMinor: 200, PostDonationsMinor: 200}}}, nil
	}}}
	result, err := uc.calculateAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
		AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, "2026-10-15T00:00:00Z"), To: incomeTime(t, "2026-12-19T00:00:00Z"),
	})
	require.NoError(t, err)
	require.Len(t, result.Points, 3)
	require.Equal(t, "2026-10-15", result.Points[0].From)
	require.Equal(t, "2026-10-31", result.Points[0].To)
	require.Equal(t, "2026-12-18", result.Points[2].To)
	require.EqualValues(t, 300, *result.Totals.DonationsMinor)
	require.Equal(t, &dto.DonationSources{PostsMinor: 200, ProfileMinor: 100}, result.DonationSources)
}

func TestAuthorIncomeRepositoryErrorsAndOverflow(t *testing.T) {
	req := dto.AuthorIncomeRequest{AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, "2026-12-01T00:00:00Z"), To: incomeTime(t, "2026-12-03T00:00:00Z")}
	for _, cause := range []error{models.ErrAuthorNotFound, context.Canceled, errors.New("database failure")} {
		uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error) {
			return nil, cause
		}}}
		_, err := uc.calculateAuthorIncome(context.Background(), req)
		require.ErrorIs(t, err, cause)
		if errors.Is(cause, models.ErrAuthorNotFound) {
			require.ErrorIs(t, err, ErrNotFound)
		}
	}
	uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error) {
		return &dto.AuthorIncomeData{Buckets: []dto.IncomeBucket{
			{Date: incomeTime(t, "2026-12-01T00:00:00Z"), DonationsMinor: math.MaxInt64}, {Date: incomeTime(t, "2026-12-02T00:00:00Z"), DonationsMinor: 1},
		}}, nil
	}}}
	_, err := uc.calculateAuthorIncome(context.Background(), req)
	require.ErrorContains(t, err, "overflowing")
}

type statisticsUsecaseMethod struct {
	sort             string
	repositoryMethod string
	call             func(*MonetizationUsecase, context.Context, dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error)
}

func statisticsUsecaseMethods() []statisticsUsecaseMethod {
	return []statisticsUsecaseMethod{
		{"donations_desc", "GetPostStatisticsByDonations", (*MonetizationUsecase).GetPostStatisticsByDonations},
		{"donations_asc", "GetPostStatisticsByDonations", (*MonetizationUsecase).GetPostStatisticsByDonations},
		{"subscribers_desc", "GetPostStatisticsBySubscribers", (*MonetizationUsecase).GetPostStatisticsBySubscribers},
		{"subscribers_asc", "GetPostStatisticsBySubscribers", (*MonetizationUsecase).GetPostStatisticsBySubscribers},
	}
}

func TestPostStatisticsPagination(t *testing.T) {
	for _, method := range statisticsUsecaseMethods() {
		for _, size := range []int{0, 1, 20, 21} {
			t.Run(fmt.Sprintf("%s/%d", method.sort, size), func(t *testing.T) {
				repo := mock_monetization_usecase.NewMockMonetizationRepository(t)
				uc := &MonetizationUsecase{repo: repo}
				req := dto.PostStatisticsRequest{AuthorID: uuid.New(), From: incomeTime(t, "2026-12-01T00:00:00Z"), To: incomeTime(t, "2026-12-02T00:00:00Z"), Sort: method.sort}
				items := make([]dto.PostStatistics, size)
				for i := range items {
					amount, count := int64(100), int64(3)
					items[i] = dto.PostStatistics{PostID: uuid.New(), DonationsMinor: &amount, NewSubscribersCount: &count}
				}
				repo.On(method.repositoryMethod, context.Background(), req, 21).Return(items, nil).Once()
				page, err := method.call(uc, context.Background(), req)
				require.NoError(t, err)
				require.Equal(t, items[:min(size, 20)], page.Items)
				if size <= 20 {
					require.False(t, page.HasMore)
					return
				}
				require.True(t, page.HasMore)
				// The next query must continue after the last returned item, not the lookahead row.
				value := int64(100)
				if method.sort == "subscribers_asc" || method.sort == "subscribers_desc" {
					value = 3
				}
				req.After = &dto.PostStatisticsCursor{PostID: items[19].PostID, Value: value}
				repo.On(method.repositoryMethod, context.Background(), req, 21).Return(items[20:], nil).Once()
				last, err := method.call(uc, context.Background(), req)
				require.NoError(t, err)
				require.Equal(t, items[20:], last.Items)
				require.False(t, last.HasMore)
			})
		}
	}
}

func TestPostStatisticsRepositoryErrors(t *testing.T) {
	for _, method := range statisticsUsecaseMethods() {
		for _, cause := range []error{models.ErrAuthorNotFound, context.Canceled, errors.New("database failure")} {
			t.Run(method.sort+"/"+cause.Error(), func(t *testing.T) {
				repo := mock_monetization_usecase.NewMockMonetizationRepository(t)
				req := dto.PostStatisticsRequest{Sort: method.sort}
				repo.On(method.repositoryMethod, context.Background(), req, 21).Return(nil, cause).Once()
				result, err := method.call(&MonetizationUsecase{repo: repo}, context.Background(), req)
				require.Nil(t, result)
				require.ErrorIs(t, err, cause)
				if errors.Is(cause, models.ErrAuthorNotFound) {
					require.ErrorIs(t, err, ErrNotFound)
				}
			})
		}
	}
}

func TestPostStatisticsByIDs(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", empty), func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockMonetizationRepository(t)
			req := dto.PostStatisticsRequest{AuthorID: uuid.New(), From: incomeTime(t, "2026-12-01T00:00:00Z"), To: incomeTime(t, "2026-12-02T00:00:00Z"), PostIDs: []uuid.UUID{uuid.New(), uuid.New()}}
			amount, count, zero := int64(100), int64(3), int64(0)
			items := []dto.PostStatistics{{PostID: req.PostIDs[0], DonationsMinor: &amount, NewSubscribersCount: &count}, {PostID: req.PostIDs[1], DonationsMinor: &zero, NewSubscribersCount: &zero}}
			if empty {
				req.PostIDs = nil
				items = nil
			}
			repo.On("GetPostStatisticsByIDs", context.Background(), req).Return(items, nil).Once()
			got, err := (&MonetizationUsecase{repo: repo}).GetPostStatisticsByIDs(context.Background(), req)
			require.NoError(t, err)
			require.Equal(t, items, got)
		})
	}
	for _, cause := range []error{models.ErrAuthorNotFound, context.Canceled, errors.New("database failure")} {
		t.Run(cause.Error(), func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockMonetizationRepository(t)
			req := dto.PostStatisticsRequest{PostIDs: []uuid.UUID{uuid.New()}}
			repo.On("GetPostStatisticsByIDs", context.Background(), req).Return(nil, cause).Once()
			got, err := (&MonetizationUsecase{repo: repo}).GetPostStatisticsByIDs(context.Background(), req)
			require.Nil(t, got)
			require.ErrorIs(t, err, cause)
			if errors.Is(cause, models.ErrAuthorNotFound) {
				require.ErrorIs(t, err, ErrNotFound)
			}
		})
	}
}

func TestAuthorIncomePartialDay(t *testing.T) {
	uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error) {
		return &dto.AuthorIncomeData{}, nil
	}}}
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	for _, created := range []string{"2025-01-01T00:00:00Z", "2025-03-01T00:00:00Z"} {
		result, err := uc.calculateAuthorIncome(t.Context(), dto.AuthorIncomeRequest{
			AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, created), Timezone: "Europe/Moscow",
			From: incomeTime(t, "2025-02-01T21:00:00Z").In(loc), To: incomeTime(t, "2025-02-01T23:00:00Z").In(loc),
		})
		require.NoError(t, err)
		require.Equal(t, "2025-02-02", result.Period.To)
		require.Len(t, result.Points, 1)
		require.Equal(t, "2025-02-02", result.Points[0].To)
	}
}

func TestAuthorIncomeIdentityErrors(t *testing.T) {
	ctx := t.Context()
	authorID := uuid.New()
	users := mock_monetization_usecase.NewMockIdentityClient(t)
	uc := &MonetizationUsecase{identity: users}
	params := statistics.PeriodParams{Period: "all", Timezone: "UTC"}

	users.EXPECT().GetUsers(ctx, []uuid.UUID{authorID}).Return(map[uuid.UUID]*identity.UserInfo{authorID: {}}, nil).Once()
	_, err := uc.GetAuthorIncome(ctx, authorID, params)
	require.ErrorIs(t, err, ErrForbidden)

	users.EXPECT().GetUsers(ctx, []uuid.UUID{authorID}).Return(nil, context.DeadlineExceeded).Once()
	_, err = uc.GetAuthorIncome(ctx, authorID, params)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
