package usecase

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/google/uuid"
)

func (uc *MonetizationUsecase) GetAuthorIncome(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (*dto.AuthorIncome, error) {
	users, err := uc.identity.GetUsers(ctx, []uuid.UUID{authorID})
	if err != nil {
		return nil, fmt.Errorf("get statistics author: %w", err)
	}

	author := users[authorID]
	if author == nil || author.AuthorCreatedAt == nil {
		return nil, ErrForbidden
	}

	from, to, err := params.Resolve(*author.AuthorCreatedAt, time.Now())
	if err != nil {
		return nil, fmt.Errorf("resolve statistics period: %w: %w", ErrValidation, err)
	}

	return uc.calculateAuthorIncome(ctx, dto.AuthorIncomeRequest{
		AuthorID:        authorID,
		AuthorCreatedAt: *author.AuthorCreatedAt,
		From:            from,
		To:              to,
		Timezone:        params.Timezone,
	})
}

func (uc *MonetizationUsecase) calculateAuthorIncome(ctx context.Context, req dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
	from, to := req.From, req.To
	groupBy := "day"
	if to.After(from.AddDate(0, 0, 31)) {
		groupBy = "month"
	}

	result := &dto.AuthorIncome{
		Period:   dto.IncomePeriod{From: from.Format(time.DateOnly), To: to.Add(-time.Nanosecond).Format(time.DateOnly)},
		GroupBy:  groupBy,
		Currency: "RUB",
		Points:   make([]dto.IncomePoint, 0),
	}

	if !to.After(req.AuthorCreatedAt) { // весь переданный период - до создания автора
		for start := from; start.Before(to); {
			end, _ := incomeGroupBounds(start, to, groupBy)
			result.Points = append(result.Points, dto.IncomePoint{
				From: start.Format(time.DateOnly), To: end.Add(-time.Nanosecond).Format(time.DateOnly),
			})
			start = end
		}
		return result, nil
	}

	data, err := uc.repo.GetAuthorIncome(ctx, req, groupBy)
	if err != nil {
		return nil, mapRepoError("get author income", err)
	}

	buckets := make(map[string]dto.IncomeBucket, len(data.Buckets))
	for _, bucket := range data.Buckets {
		buckets[bucket.Date.Format(time.DateOnly)] = bucket
	}

	var (
		subscriptions, donations int64
		sources                  dto.DonationSources
	)
	for start := from; start.Before(to); {
		end, key := incomeGroupBounds(start, to, groupBy)

		point := dto.IncomePoint{From: start.Format(time.DateOnly), To: end.Add(-time.Nanosecond).Format(time.DateOnly)}
		if end.After(req.AuthorCreatedAt) {
			bucket := buckets[key]
			if bucket.SubscriptionsMinor < 0 || bucket.DonationsMinor < 0 ||
				subscriptions > math.MaxInt64-bucket.SubscriptionsMinor || donations > math.MaxInt64-bucket.DonationsMinor {
				return nil, fmt.Errorf("get author income: invalid or overflowing amounts")
			}
			point.SubscriptionsMinor = &bucket.SubscriptionsMinor
			point.DonationsMinor = &bucket.DonationsMinor
			subscriptions += bucket.SubscriptionsMinor
			donations += bucket.DonationsMinor
			sources.PostsMinor += bucket.PostDonationsMinor
			sources.ProfileMinor += bucket.ProfileDonationsMinor
		}
		result.Points = append(result.Points, point)
		start = end
	}

	result.Totals = dto.IncomeAmounts{SubscriptionsMinor: &subscriptions, DonationsMinor: &donations}
	result.DonationSources = &sources
	return result, nil
}

func incomeGroupBounds(start, to time.Time, groupBy string) (time.Time, string) {
	end := start.AddDate(0, 0, 1)
	key := start.Format(time.DateOnly)
	if groupBy == "month" {
		month := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location())
		end = month.AddDate(0, 1, 0)
		key = month.Format(time.DateOnly)
	}
	if end.After(to) {
		end = to
	}
	return end, key
}

const limit = 20

func newPostStatisticsPage(items []dto.PostStatistics) *dto.PostStatisticsPage {
	return &dto.PostStatisticsPage{
		Items:   items[:min(len(items), limit)],
		HasMore: len(items) > limit,
	}
}

func (uc *MonetizationUsecase) GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	items, err := uc.repo.GetPostStatisticsByDonations(ctx, req, limit+1)
	if err != nil {
		return nil, mapRepoError("get post statistics by donations", err)
	}
	return newPostStatisticsPage(items), nil
}

func (uc *MonetizationUsecase) GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	items, err := uc.repo.GetPostStatisticsBySubscribers(ctx, req, limit+1)
	if err != nil {
		return nil, mapRepoError("get post statistics by subscribers", err)
	}
	return newPostStatisticsPage(items), nil
}

func (uc *MonetizationUsecase) GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
	statistics, err := uc.repo.GetPostStatisticsByIDs(ctx, req)
	if err != nil {
		return nil, mapRepoError("get post statistics by ids", err)
	}
	return statistics, nil
}

func (uc *MonetizationUsecase) RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error {
	if err := uc.repo.RegisterAuthorPost(ctx, authorID, postID); err != nil {
		return mapRepoError("register author post", err)
	}
	return nil
}
