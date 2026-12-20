package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	money "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

func (uc *ContentUsecase) CreatePostView(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error {
	if userID == nil {
		return ErrUnauthorized
	}

	if err := uc.repo.CreatePostView(ctx, *userID, postID); err != nil {
		return mapRepoError("create post view", err)
	}

	return nil
}

const (
	StatisticsPeriod7Days  = "7d"
	StatisticsPeriod30Days = "30d"
	StatisticsPeriodYear   = "year"
	StatisticsPeriodAll    = "all"
)

const statisticsPageSize = 20

type postStatisticsPage = feed.Page[dto.PostStatisticsItem, dto.PostStatisticsCursor]

func (uc *ContentUsecase) GetPostStatistics(ctx context.Context, userID *uuid.UUID, params dto.PostStatisticsParams) (*dto.PostStatisticsPage, error) {
	codec := cursor.Codec[dto.PostStatisticsCursor]{
		Kind: "author_post_statistics",
		Valid: func(c *dto.PostStatisticsCursor) bool {
			return c.AuthorID == *userID && !c.From.IsZero() && c.To.After(c.From) &&
				c.Value >= 0 && c.PostID != uuid.Nil
		},
	}

	getPage := uc.getLocalPostStatistics
	switch params.Sort {
	case dto.PostStatisticsSortDonationsDesc, dto.PostStatisticsSortDonationsAsc, // сортировка по полям из monetization
		dto.PostStatisticsSortSubscribersDesc, dto.PostStatisticsSortSubscribersAsc:

		getPage = uc.getFinancialPostStatistics
		codec.Kind = "author_financial_post_statistics"

	case dto.PostStatisticsSortNew, dto.PostStatisticsSortOld, // сортировка по полям из content
		dto.PostStatisticsSortViewsDesc, dto.PostStatisticsSortViewsAsc,
		dto.PostStatisticsSortLikesDesc, dto.PostStatisticsSortLikesAsc:
	default:
		return nil, ErrValidation
	}

	after, err := codec.Decode(params.Cursor)
	if err != nil {
		return nil, fmt.Errorf("decode post statistics cursor: %w: %w", ErrValidation, err)
	}

	users, err := uc.identity.GetUsers(ctx, []uuid.UUID{*userID})
	if err != nil {
		return nil, fmt.Errorf("get statistics author: %w", err)
	}
	author := users[*userID]
	if author == nil || author.AuthorCreatedAt == nil {
		return nil, ErrForbidden
	}

	var scope dto.PostStatisticsScope
	if after != nil {
		scope = after.PostStatisticsScope
	} else {
		scope, err = resolvePostStatisticsScope(*userID, params, *author.AuthorCreatedAt)
		if err != nil {
			return nil, err
		}
	}
	if !scope.To.After(*author.AuthorCreatedAt) || !scope.To.After(scope.From) { // если пришел период до создания автора или невалидный, отдаем пустую страницу
		return newPostStatisticsPage(scope, params.Timezone, []dto.PostStatisticsItem{}, nil)
	}

	query := dto.PostStatisticsQuery{PostStatisticsScope: scope, Sort: params.Sort, Query: params.Query}
	page, err := getPage(ctx, query, after)
	if err != nil {
		return nil, err
	}

	next, err := codec.Encode(page.Next)
	if err != nil {
		return nil, fmt.Errorf("encode post statistics cursor: %w", err)
	}
	return newPostStatisticsPage(scope, params.Timezone, page.Items, next)
}

func newPostStatisticsPage(scope dto.PostStatisticsScope, timezone string, items []dto.PostStatisticsItem, next *string) (*dto.PostStatisticsPage, error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("statistics timezone: %w: %w", ErrValidation, err)
	}
	return &dto.PostStatisticsPage{
		Period: dto.StatisticsPeriod{
			From: scope.From.In(loc).Format(time.DateOnly),
			To:   scope.To.Add(-time.Nanosecond).In(loc).Format(time.DateOnly),
		},
		Currency:   "RUB",
		Items:      items,
		NextCursor: next,
	}, nil
}

// Подготавливает корректный период
func resolvePostStatisticsScope(authorID uuid.UUID, params dto.PostStatisticsParams, createdAt time.Time) (dto.PostStatisticsScope, error) {
	loc, err := time.LoadLocation(params.Timezone)
	if err != nil {
		return dto.PostStatisticsScope{}, fmt.Errorf("statistics timezone: %w: %w", ErrValidation, err)
	}

	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from, to := today, today.AddDate(0, 0, 1)

	if params.From != "" {
		from, err = time.ParseInLocation(time.DateOnly, params.From, loc)
		if err != nil {
			return dto.PostStatisticsScope{}, fmt.Errorf("statistics from: %w: %w", ErrValidation, err)
		}
		to, err = time.ParseInLocation(time.DateOnly, params.To, loc)
		if err != nil {
			return dto.PostStatisticsScope{}, fmt.Errorf("statistics to: %w: %w", ErrValidation, err)
		}
		to = to.AddDate(0, 0, 1)
	} else {
		switch params.Period {
		case StatisticsPeriod7Days:
			from = today.AddDate(0, 0, -6)
		case StatisticsPeriod30Days:
			from = today.AddDate(0, 0, -29)
		case StatisticsPeriodYear:
			from = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -11, 0)
		case StatisticsPeriodAll:
			created := createdAt.In(loc)
			from = time.Date(created.Year(), created.Month(), created.Day(), 0, 0, 0, 0, loc)
		}
	}
	if to.After(now) {
		to = now
	}
	return dto.PostStatisticsScope{AuthorID: authorID, From: from, To: to}, nil
}

func (uc *ContentUsecase) getLocalPostStatistics(ctx context.Context, query dto.PostStatisticsQuery, after *dto.PostStatisticsCursor) (*postStatisticsPage, error) {
	items, err := uc.repo.GetStatisticsPosts(ctx, query, after, statisticsPageSize+1)
	if err != nil {
		return nil, mapRepoError("get statistics posts", err)
	}

	page := feed.Paginate(items, statisticsPageSize, func(item dto.PostStatisticsItem) dto.PostStatisticsCursor {
		next := dto.PostStatisticsCursor{PostStatisticsScope: query.PostStatisticsScope, PostID: item.ID, PublishedAt: item.PublishedAt}
		switch query.Sort {
		case dto.PostStatisticsSortViewsDesc, dto.PostStatisticsSortViewsAsc:
			next.Value = *item.ViewsCount
		case dto.PostStatisticsSortLikesDesc, dto.PostStatisticsSortLikesAsc:
			next.Value = *item.LikesCount
		}
		return next
	})

	if err := uc.fillPostStatistics(ctx, query, page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

func (uc *ContentUsecase) getStatisticsMoney(ctx context.Context, req money.PostStatisticsRequest) (*money.PostStatisticsPage, error) {
	page, err := uc.monetization.GetPostStatistics(ctx, req)
	if err != nil {
		if errors.Is(err, money.ErrInvalidRequest) {
			return nil, fmt.Errorf("get monetization statistics: %w: %w", ErrValidation, err)
		}
		return nil, fmt.Errorf("get monetization statistics: %w", err)
	}
	return page, nil
}

func (uc *ContentUsecase) fillPostStatistics(ctx context.Context, query dto.PostStatisticsQuery, posts []dto.PostStatisticsItem) error {
	if len(posts) == 0 {
		return nil
	}

	ids := make([]uuid.UUID, len(posts))
	for i, post := range posts {
		ids[i] = post.ID
	}

	page, err := uc.getStatisticsMoney(ctx, money.PostStatisticsRequest{
		AuthorID: query.AuthorID,
		From:     query.From,
		To:       query.To,
		PostIDs:  ids,
		Sort:     dto.PostStatisticsSortNew, // передаем любое неденежное поле для сортировки
	})
	if err != nil {
		return err
	}

	byID := make(map[uuid.UUID]money.PostStatistics, len(page.Items))
	for _, item := range page.Items {
		byID[item.PostID] = item
	}

	for i, post := range posts {
		applyStatisticsMoney(&posts[i], byID[post.ID])
	}

	return nil
}

func applyStatisticsMoney(item *dto.PostStatisticsItem, stats money.PostStatistics) {
	item.DonationsMinor = stats.DonationsMinor
	item.NewSubscribersCount = stats.NewSubscribersCount
}

func financialStatisticsValue(sort string, donations, subscribers *int64) *int64 {
	switch sort {
	case dto.PostStatisticsSortDonationsDesc, dto.PostStatisticsSortDonationsAsc:
		return donations
	default:
		return subscribers
	}
}

func (uc *ContentUsecase) getFinancialPostStatistics(ctx context.Context, query dto.PostStatisticsQuery, after *dto.PostStatisticsCursor) (*postStatisticsPage, error) {
	page := &postStatisticsPage{Items: make([]dto.PostStatisticsItem, 0, statisticsPageSize)}
	req := money.PostStatisticsRequest{
		AuthorID: query.AuthorID,
		From:     query.From,
		To:       query.To,
		Sort:     query.Sort,
	}

	if after != nil {
		req.After = &money.PostStatisticsCursor{PostID: after.PostID, Value: after.Value}
	}

	for {
		batch, err := uc.getStatisticsMoney(ctx, req)
		if err != nil {
			return nil, err
		}

		if len(batch.Items) == 0 {
			return page, nil
		}

		posts, err := uc.statisticsPostsByID(ctx, query, batch.Items)
		if err != nil {
			return nil, err
		}

		for _, item := range batch.Items {
			post, ok := posts[item.PostID]
			if !ok {
				continue
			}

			if len(page.Items) == statisticsPageSize {
				setFinancialNextCursor(page, query)
				return page, nil
			}
			applyStatisticsMoney(&post, item)
			page.Items = append(page.Items, post)
		}

		if !batch.HasMore {
			return page, nil
		}

		// Без поиска has_more уже подтверждает наличие следующего поста
		if len(page.Items) == statisticsPageSize && query.Query == "" {
			setFinancialNextCursor(page, query)
			return page, nil
		}

		// Последний пост в ответе monetization мог не пройти поиск по заголовку
		last := batch.Items[len(batch.Items)-1]
		value := financialStatisticsValue(query.Sort, last.DonationsMinor, last.NewSubscribersCount)
		req.After = &money.PostStatisticsCursor{PostID: last.PostID, Value: *value}
	}
}

func setFinancialNextCursor(page *postStatisticsPage, query dto.PostStatisticsQuery) {
	last := page.Items[len(page.Items)-1]
	page.Next = &dto.PostStatisticsCursor{
		PostStatisticsScope: query.PostStatisticsScope,
		PostID:              last.ID,
		Value:               *financialStatisticsValue(query.Sort, last.DonationsMinor, last.NewSubscribersCount),
	}
}

func (uc *ContentUsecase) statisticsPostsByID(ctx context.Context, query dto.PostStatisticsQuery, items []money.PostStatistics) (map[uuid.UUID]dto.PostStatisticsItem, error) {
	ids := make([]uuid.UUID, len(items))
	for i, item := range items {
		ids[i] = item.PostID
	}

	posts, err := uc.repo.GetStatisticsPostsByIDs(ctx, query, ids)
	if err != nil {
		return nil, mapRepoError("get statistics posts by ids", err)
	}

	byID := make(map[uuid.UUID]dto.PostStatisticsItem, len(posts))
	for _, post := range posts {
		byID[post.ID] = post
	}
	return byID, nil
}
