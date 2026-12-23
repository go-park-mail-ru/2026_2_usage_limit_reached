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

	createdAt, err := uc.statisticsAuthorCreatedAt(ctx, *userID)
	if err != nil {
		return nil, err
	}

	var scope dto.StatisticsScope
	if after != nil {
		scope = after.StatisticsScope
	} else {
		scope.AuthorID = *userID
		scope.From, scope.To, err = params.Resolve(createdAt, time.Now())
		if err != nil {
			return nil, fmt.Errorf("resolve statistics period: %w: %w", ErrValidation, err)
		}
	}
	if !scope.To.After(createdAt) || !scope.To.After(scope.From) { // если пришел период до создания автора или невалидный, отдаем пустую страницу
		return newPostStatisticsPage(scope, params.Timezone, []dto.PostStatisticsItem{}, nil)
	}

	query := dto.PostStatisticsQuery{StatisticsScope: scope, Sort: params.Sort, Query: params.Query}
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

func newPostStatisticsPage(scope dto.StatisticsScope, timezone string, items []dto.PostStatisticsItem, next *string) (*dto.PostStatisticsPage, error) {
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

func (uc *ContentUsecase) statisticsAuthorCreatedAt(ctx context.Context, authorID uuid.UUID) (time.Time, error) {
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

func (uc *ContentUsecase) getLocalPostStatistics(ctx context.Context, query dto.PostStatisticsQuery, after *dto.PostStatisticsCursor) (*postStatisticsPage, error) {
	items, err := uc.repo.GetStatisticsPosts(ctx, query, after, statisticsPageSize+1)
	if err != nil {
		return nil, mapRepoError("get statistics posts", err)
	}

	page := feed.Paginate(items, statisticsPageSize, func(item dto.PostStatisticsItem) dto.PostStatisticsCursor {
		next := dto.PostStatisticsCursor{StatisticsScope: query.StatisticsScope, PostID: item.ID, PublishedAt: item.PublishedAt}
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
		StatisticsScope: query.StatisticsScope,
		PostID:          last.ID,
		Value:           *financialStatisticsValue(query.Sort, last.DonationsMinor, last.NewSubscribersCount),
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
