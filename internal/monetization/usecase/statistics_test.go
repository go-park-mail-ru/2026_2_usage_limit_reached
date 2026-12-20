package usecase

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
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
	result, err := uc.GetAuthorIncome(context.Background(), req)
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
			result, err := uc.GetAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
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
			result, err := uc.GetAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
				AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, tt.from), To: incomeTime(t, tt.to), Timezone: tt.timezone,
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
	result, err := uc.GetAuthorIncome(context.Background(), dto.AuthorIncomeRequest{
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

func TestStatisticsIntervalValidation(t *testing.T) {
	base := dto.AuthorIncomeRequest{AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, "2026-12-01T00:00:00Z"), To: incomeTime(t, "2026-12-02T00:00:00Z")}
	tests := map[string]func(*dto.AuthorIncomeRequest){
		"zero from":      func(r *dto.AuthorIncomeRequest) { r.From = time.Time{} },
		"empty interval": func(r *dto.AuthorIncomeRequest) { r.To = r.From },
		"reversed":       func(r *dto.AuthorIncomeRequest) { r.From, r.To = r.To, r.From },
		"future":         func(r *dto.AuthorIncomeRequest) { r.To = incomeTime(t, "2026-12-22T00:00:00Z") },
		"timezone":       func(r *dto.AuthorIncomeRequest) { r.Timezone = "not/a/timezone" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			req := base
			mutate(&req)
			_, err := resolveStatisticsInterval(req.From, req.To, req.Timezone, incomeTime(t, "2026-12-20T12:00:00Z"))
			require.ErrorIs(t, err, ErrValidation)
		})
	}
}

func TestAuthorIncomeRepositoryErrorsAndOverflow(t *testing.T) {
	req := dto.AuthorIncomeRequest{AuthorID: uuid.New(), AuthorCreatedAt: incomeTime(t, "2020-01-01T00:00:00Z"), From: incomeTime(t, "2026-12-01T00:00:00Z"), To: incomeTime(t, "2026-12-03T00:00:00Z")}
	for _, cause := range []error{models.ErrAuthorNotFound, context.Canceled, errors.New("database failure")} {
		uc := &MonetizationUsecase{repo: incomeRepositoryStub{get: func(context.Context, dto.AuthorIncomeRequest, string) (*dto.AuthorIncomeData, error) {
			return nil, cause
		}}}
		_, err := uc.GetAuthorIncome(context.Background(), req)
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
	_, err := uc.GetAuthorIncome(context.Background(), req)
	require.ErrorContains(t, err, "overflowing")
}

func TestStatisticsIntervalQueryBoundary(t *testing.T) {
	now := incomeTime(t, "2026-12-20T12:00:00Z")
	from := incomeTime(t, "2026-12-19T21:00:00Z")
	to := incomeTime(t, "2026-12-20T21:00:00Z")
	interval, err := resolveStatisticsInterval(from, to, "Europe/Moscow", now)
	require.NoError(t, err)
	require.True(t, interval.from.Equal(from))
	require.True(t, interval.to.Equal(now))
	require.Equal(t, "2026-12-20", interval.from.Format(time.DateOnly))

	pastTo := incomeTime(t, "2026-12-19T00:00:00Z")
	pastFrom := pastTo.AddDate(0, 0, -1)
	interval, err = resolveStatisticsInterval(pastFrom, pastTo, "", now)
	require.NoError(t, err)
	require.True(t, interval.to.Equal(pastTo))
	require.Equal(t, "UTC", interval.timezone)
}

func TestAuthorIncomeMissingAuthorCreatedAt(t *testing.T) {
	_, err := (&MonetizationUsecase{}).GetAuthorIncome(context.Background(), dto.AuthorIncomeRequest{})
	require.ErrorIs(t, err, ErrValidation)
}
