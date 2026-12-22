package usecase

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

func (uc *MonetizationUsecase) GetAuthorIncome(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (*dto.AuthorIncome, error) {
	req, err := uc.authorStatisticsRequest(ctx, authorID, params)
	if err != nil {
		return nil, err
	}
	return uc.calculateAuthorIncome(ctx, req)
}

func (uc *MonetizationUsecase) authorStatisticsRequest(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (dto.AuthorStatisticsRequest, error) {
	createdAt, err := uc.statisticsAuthorCreatedAt(ctx, authorID)
	if err != nil {
		return dto.AuthorStatisticsRequest{}, err
	}

	from, to, err := params.Resolve(createdAt, time.Now())
	if err != nil {
		return dto.AuthorStatisticsRequest{}, fmt.Errorf("resolve statistics period: %w: %w", ErrValidation, err)
	}

	return dto.AuthorStatisticsRequest{
		AuthorID:        authorID,
		AuthorCreatedAt: createdAt,
		From:            from,
		To:              to,
		Timezone:        params.Timezone,
	}, nil
}

func (uc *MonetizationUsecase) calculateAuthorIncome(ctx context.Context, req dto.AuthorStatisticsRequest) (*dto.AuthorIncome, error) {
	from, to := req.From, req.To
	groupBy := statisticsGroupBy(from, to)

	result := &dto.AuthorIncome{
		Period:   dto.StatisticsPeriod{From: from.Format(time.DateOnly), To: to.Add(-time.Nanosecond).Format(time.DateOnly)},
		GroupBy:  groupBy,
		Currency: "RUB",
		Points:   make([]dto.IncomePoint, 0),
	}

	if !to.After(req.AuthorCreatedAt) { // весь переданный период - до создания автора
		for start := from; start.Before(to); {
			end, _ := statisticsGroupBounds(start, to, groupBy)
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
		end, key := statisticsGroupBounds(start, to, groupBy)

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

func statisticsGroupBy(from, to time.Time) string {
	if to.After(from.AddDate(0, 0, 31)) {
		return "month"
	}
	return "day"
}

func statisticsGroupBounds(start, to time.Time, groupBy string) (time.Time, string) {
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

func (uc *MonetizationUsecase) GetAuthorSubscribersStatistics(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (*dto.AuthorSubscribersStatistics, error) {
	req, err := uc.authorStatisticsRequest(ctx, authorID, params)
	if err != nil {
		return nil, err
	}

	groupBy := statisticsGroupBy(req.From, req.To)
	result := &dto.AuthorSubscribersStatistics{
		Period:  dto.StatisticsPeriod{From: req.From.Format(time.DateOnly), To: req.To.Add(-time.Nanosecond).Format(time.DateOnly)},
		GroupBy: groupBy,
		Tiers:   []dto.SubscriberTier{},
		Points:  []dto.SubscriberPoint{},
	}

	atStart := make(map[uuid.UUID]int64)
	var initial int64
	byDate := make(map[string]map[uuid.UUID]int64)
	if req.To.After(req.AuthorCreatedAt) {
		query := req
		if query.From.Before(req.AuthorCreatedAt) {
			query.From = req.AuthorCreatedAt
		}

		changes, tiers, count, err := uc.repo.GetAuthorSubscribersStatistics(ctx, query, groupBy)
		if err != nil {
			return nil, mapRepoError("get author subscriber statistics", err)
		}

		result.NewSubscriptionsCount = &count
		result.Tiers = subscriberTiers(tiers)
		for _, change := range changes {
			if change.Date == nil { // точка перед выбранным периодом (начальное число подписчиков)
				atStart[change.TierID] = change.Change
				initial += change.Change
				continue
			}

			key := change.Date.Format(time.DateOnly)
			if byDate[key] == nil {
				byDate[key] = make(map[uuid.UUID]int64)
			}
			byDate[key][change.TierID] = change.Change
		}
	}

	for start := req.From; start.Before(req.To); {
		end, key := statisticsGroupBounds(start, req.To, groupBy)
		point := dto.SubscriberPoint{From: start.Format(time.DateOnly), To: end.Add(-time.Nanosecond).Format(time.DateOnly)}
		if end.After(req.AuthorCreatedAt) {
			point.ByTier = make(map[string]int64, len(result.Tiers))
			var total int64
			for i := range result.Tiers {
				tier := &result.Tiers[i]
				tier.ActiveChange += byDate[key][tier.ID]               // считаем измнеение количества подписчиков для точки
				tier.ActiveAtEnd = atStart[tier.ID] + tier.ActiveChange // считаем конечное число подписчиков в точке
				point.ByTier[tier.ID.String()] = tier.ActiveAtEnd
				total += tier.ActiveAtEnd // общее количество подписчиков за период
			}
			point.ActiveCount = &total
			result.ActiveAtEnd = &total
		}
		result.Points = append(result.Points, point)
		start = end
	}

	if result.ActiveAtEnd != nil {
		result.ActiveChange = new(*result.ActiveAtEnd - initial)
	}
	return result, nil
}

func subscriberTiers(tiers map[uuid.UUID]*models.SubscriptionTier) []dto.SubscriberTier {
	result := make([]dto.SubscriberTier, 0, len(tiers))
	for _, tier := range tiers {
		status := dto.TierStatusOpen
		if tier.ArchivedAt != nil {
			status = dto.TierStatusArchived
		}
		result = append(result, dto.SubscriberTier{ID: tier.ID, Name: tier.Name, Status: status})
	}

	slices.SortFunc(result, func(a, b dto.SubscriberTier) int { // сортируем для корректного отображения на фронте
		if order := cmp.Compare(tiers[a.ID].PriceMinor, tiers[b.ID].PriceMinor); order != 0 {
			return order
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	return result
}

func (uc *MonetizationUsecase) UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error {
	if err := uc.repo.UpdateSubscriberNickname(ctx, userID, nickname); err != nil {
		return mapRepoError("update subscriber nickname", err)
	}
	return nil
}

func (uc *MonetizationUsecase) statisticsAuthorCreatedAt(ctx context.Context, authorID uuid.UUID) (time.Time, error) {
	users, err := uc.identity.GetUsers(ctx, []uuid.UUID{authorID})
	if err != nil {
		return time.Time{}, fmt.Errorf("get statistics author: %w", err)
	}

	author := users[authorID]
	if author == nil || author.AuthorCreatedAt == nil {
		return time.Time{}, ErrForbidden
	}
	return *author.AuthorCreatedAt, nil
}

func (uc *MonetizationUsecase) GetActiveSubscribers(ctx context.Context, authorID uuid.UUID, params dto.ActiveSubscribersParams) (*dto.ActiveSubscribersPage, error) {
	codec := cursor.Codec[dto.ActiveSubscribersCursor]{
		Kind: "author_active_subscribers",
		Valid: func(c *dto.ActiveSubscribersCursor) bool {
			return c.AuthorID == authorID && c.Sort == params.Sort && c.Query == params.Query &&
				c.UserID != uuid.Nil && !c.SubscribedAt.IsZero() && c.PriceMinor > 0
		},
	}

	after, err := codec.Decode(params.Cursor)
	if err != nil {
		return nil, cursor.ErrInvalidCursor
	}

	if _, err := uc.statisticsAuthorCreatedAt(ctx, authorID); err != nil {
		return nil, err
	}

	items, err := uc.repo.GetActiveSubscribers(ctx, authorID, params, after, limit+1)
	if err != nil {
		return nil, mapRepoError("get active subscribers", err)
	}

	page := feed.Paginate(items, limit, func(item dto.ActiveSubscriber) dto.ActiveSubscribersCursor {
		return dto.ActiveSubscribersCursor{
			AuthorID:     authorID,
			Sort:         params.Sort,
			Query:        params.Query,
			UserID:       item.User.ID,
			SubscribedAt: item.SubscribedAt,
			PriceMinor:   item.PriceMinor,
		}
	})

	next, err := codec.Encode(page.Next)
	if err != nil {
		return nil, fmt.Errorf("encode active subscribers cursor: %w", err)
	}
	return &dto.ActiveSubscribersPage{Items: page.Items, NextCursor: next}, nil
}
