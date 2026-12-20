package usecase

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

func (uc *MonetizationUsecase) GetAuthorIncome(ctx context.Context, req dto.AuthorIncomeRequest) (*dto.AuthorIncome, error) {
	if req.AuthorCreatedAt.IsZero() {
		return nil, fmt.Errorf("author creation time is required: %w", ErrValidation)
	}
	interval, err := resolveStatisticsInterval(req.From, req.To, req.Timezone, time.Now())
	if err != nil {
		return nil, err
	}

	from, to, groupBy := interval.from, interval.to, interval.groupBy
	req.Timezone = interval.timezone
	req.From = interval.from
	req.To = interval.to

	result := &dto.AuthorIncome{
		Period:   dto.IncomePeriod{From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly)},
		GroupBy:  groupBy,
		Currency: "RUB",
		Points:   make([]dto.IncomePoint, 0),
	}

	if !to.After(req.AuthorCreatedAt) { // весь переданный период - до создания автора
		for start := from; start.Before(to); {
			end, _ := incomeGroupBounds(start, to, groupBy)
			result.Points = append(result.Points, dto.IncomePoint{
				From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly),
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

		point := dto.IncomePoint{From: start.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly)}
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

type statisticsInterval struct {
	from, to time.Time
	timezone string
	groupBy  string
}

func resolveStatisticsInterval(from, to time.Time, timezone string, now time.Time) (statisticsInterval, error) {
	if timezone == "" {
		timezone = "UTC"
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return statisticsInterval{}, fmt.Errorf("invalid timezone: %w", ErrValidation)
	}

	if from.IsZero() || to.IsZero() || !from.Before(to) {
		return statisticsInterval{}, fmt.Errorf("invalid statistics interval: %w", ErrValidation)
	}

	from, to = from.In(loc), to.In(loc)
	today := now.In(loc)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if to.After(today.AddDate(0, 0, 1)) {
		return statisticsInterval{}, fmt.Errorf("statistics interval ends in the future: %w", ErrValidation)
	}

	interval := statisticsInterval{from: from, to: to, timezone: timezone, groupBy: "day"}
	if to.After(from.AddDate(0, 0, 31)) {
		interval.groupBy = "month"
	}
	if to.After(now) {
		interval.to = now
	}
	return interval, nil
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

func (uc *MonetizationUsecase) GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	codec := cursor.Codec[dto.PostDonationsCursor]{
		Kind: cursor.CursorType("post_statistics_" + req.Sort),
		Valid: func(c *dto.PostDonationsCursor) bool {
			return c.AmountMinor > 0 && c.PostID != uuid.Nil
		},
	}

	after, err := codec.Decode(req.Cursor)
	if err != nil {
		return nil, fmt.Errorf("invalid post donations cursor: %w", ErrValidation)
	}

	items, err := uc.repo.GetPostStatisticsByDonations(ctx, req, after, limit+1)
	if err != nil {
		return nil, mapRepoError("get post statistics by donations", err)
	}
	page := feed.Paginate(items, limit, func(item dto.PostStatistics) dto.PostDonationsCursor {
		return dto.PostDonationsCursor{AmountMinor: *item.DonationsMinor, PostID: item.PostID}
	})
	next, err := codec.Encode(page.Next)

	if err != nil {
		return nil, fmt.Errorf("encode post donations cursor: %w", err)
	}
	return &dto.PostStatisticsPage{Items: page.Items, NextCursor: next}, nil
}

func (uc *MonetizationUsecase) GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error) {
	codec := cursor.Codec[dto.PostSubscribersCursor]{
		Kind: cursor.CursorType("post_statistics_" + req.Sort),
		Valid: func(c *dto.PostSubscribersCursor) bool {
			return c.Count > 0 && c.PostID != uuid.Nil
		},
	}

	after, err := codec.Decode(req.Cursor)
	if err != nil {
		return nil, fmt.Errorf("invalid post subscribers cursor: %w", ErrValidation)
	}

	items, err := uc.repo.GetPostStatisticsBySubscribers(ctx, req, after, limit+1)
	if err != nil {
		return nil, mapRepoError("get post statistics by subscribers", err)
	}
	page := feed.Paginate(items, limit, func(item dto.PostStatistics) dto.PostSubscribersCursor {
		return dto.PostSubscribersCursor{Count: *item.NewSubscribersCount, PostID: item.PostID}
	})
	next, err := codec.Encode(page.Next)

	if err != nil {
		return nil, fmt.Errorf("encode post subscribers cursor: %w", err)
	}
	return &dto.PostStatisticsPage{Items: page.Items, NextCursor: next}, nil
}

func (uc *MonetizationUsecase) GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
	statistics, err := uc.repo.GetPostStatisticsByIDs(ctx, req)
	if err != nil {
		return nil, mapRepoError("get post statistics by ids", err)
	}
	return statistics, nil
}
