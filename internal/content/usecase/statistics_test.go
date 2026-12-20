package usecase

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	moneycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type statisticsIdentityStub struct {
	IdentityClient
	author *identitycontracts.UserInfo
	err    error
}

func (s statisticsIdentityStub) GetUsers(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*identitycontracts.UserInfo, error) {
	return map[uuid.UUID]*identitycontracts.UserInfo{ids[0]: s.author}, s.err
}

type statisticsRepositoryStub struct {
	Repository
	posts []dto.PostStatisticsItem
	err   error
}

func (s statisticsRepositoryStub) GetStatisticsPostsByIDs(_ context.Context, query dto.PostStatisticsQuery, ids []uuid.UUID) ([]dto.PostStatisticsItem, error) {
	result := make([]dto.PostStatisticsItem, 0)
	for _, post := range s.posts {
		for _, id := range ids {
			if post.ID == id && strings.Contains(post.Title, query.Query) {
				result = append(result, post)
			}
		}
	}
	return result, s.err
}
func (s statisticsRepositoryStub) GetStatisticsPosts(_ context.Context, query dto.PostStatisticsQuery, after *dto.PostStatisticsCursor, limit int) ([]dto.PostStatisticsItem, error) {
	result := make([]dto.PostStatisticsItem, 0)
	posts := append([]dto.PostStatisticsItem(nil), s.posts...)
	if query.Sort == "old" {
		for i, j := 0, len(posts)-1; i < j; i, j = i+1, j-1 {
			posts[i], posts[j] = posts[j], posts[i]
		}
	}
	passed := after == nil
	for _, post := range posts {
		if !passed {
			passed = post.ID == after.PostID
			continue
		}
		if strings.Contains(post.Title, query.Query) {
			result = append(result, post)
		}
		if len(result) == limit {
			break
		}
	}
	return result, s.err
}

type statisticsMoneyStub struct {
	MonetizationClient
	t         *testing.T
	items     []moneycontracts.PostStatistics
	byIDCalls int
	positions []*moneycontracts.PostStatisticsCursor
	from, to  time.Time
	err       error
}

func (s *statisticsMoneyStub) GetPostStatistics(_ context.Context, req moneycontracts.PostStatisticsRequest) (*moneycontracts.PostStatisticsPage, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.from.IsZero() {
		s.from, s.to = req.From, req.To
	} else {
		require.Equal(s.t, s.from, req.From)
		require.Equal(s.t, s.to, req.To)
	}
	page := &moneycontracts.PostStatisticsPage{Items: make([]moneycontracts.PostStatistics, 0)}
	if req.Sort == "new" {
		s.byIDCalls++
		for _, id := range req.PostIDs {
			for _, item := range s.items {
				if item.PostID == id {
					page.Items = append(page.Items, item)
				}
			}
		}
		return page, nil
	}
	require.Empty(s.t, req.PostIDs, "financial request must not contain post IDs")
	s.positions = append(s.positions, req.After)
	value := func(item moneycontracts.PostStatistics) int64 {
		if strings.HasPrefix(req.Sort, "donations_") {
			return *item.DonationsMinor
		}
		return *item.NewSubscribersCount
	}
	items := slices.Clone(s.items)
	slices.SortFunc(items, func(a, b moneycontracts.PostStatistics) int {
		if value(a) == value(b) {
			return strings.Compare(b.PostID.String(), a.PostID.String())
		}
		if strings.HasSuffix(req.Sort, "_asc") {
			return cmp.Compare(value(a), value(b))
		}
		return cmp.Compare(value(b), value(a))
	})
	if req.After != nil {
		i := slices.IndexFunc(items, func(item moneycontracts.PostStatistics) bool {
			return item.PostID == req.After.PostID && value(item) == req.After.Value
		})
		require.NotEqual(s.t, -1, i, "cursor must match a post and its metric")
		items = items[i+1:]
	}
	page.HasMore = len(items) > 20
	page.Items = items[:min(len(items), 20)]
	return page, nil
}

func statisticsFixture(t *testing.T) (*ContentUsecase, uuid.UUID, []dto.PostStatisticsItem, []moneycontracts.PostStatistics) {
	t.Helper()
	authorID := uuid.New()
	created := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	posts := make([]dto.PostStatisticsItem, 0, 45)
	money := make([]moneycontracts.PostStatistics, 0, 45)
	for i := 45; i > 0; i-- {
		id := uuid.MustParse(fmt.Sprintf("30000000-0000-4000-8000-%012d", i))
		title := "other"
		if i%4 == 0 {
			title = "match"
		}
		published := created
		views, likes := int64(2), int64(3)
		amount, count := int64(0), int64(0)
		if i%2 == 0 {
			amount = 100
		}
		if i%3 == 0 {
			count = 5
		}
		posts = append(posts, dto.PostStatisticsItem{ID: id, Title: title, PublishedAt: &published, ViewsCount: &views, LikesCount: &likes})
		money = append(money, moneycontracts.PostStatistics{PostID: id, DonationsMinor: &amount, NewSubscribersCount: &count})
	}
	uc := &ContentUsecase{repo: statisticsRepositoryStub{posts: posts}, identity: statisticsIdentityStub{author: &identitycontracts.UserInfo{ID: authorID, AuthorCreatedAt: &created}}, monetization: &statisticsMoneyStub{t: t, items: money}}
	return uc, authorID, posts, money
}

func TestPostStatisticsFinancialPagination(t *testing.T) {
	for _, sort := range []string{"donations_desc", "donations_asc", "subscribers_desc", "subscribers_asc"} {
		for _, query := range []string{"", "match", "missing"} {
			t.Run(sort+"/"+query, func(t *testing.T) {
				uc, author, posts, money := statisticsFixture(t)
				params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: sort, Query: query}
				expectedZero, expectedPositive := make([]uuid.UUID, 0), make([]uuid.UUID, 0)
				for i, post := range posts {
					if !strings.Contains(post.Title, query) {
						continue
					}
					value := money[i].NewSubscribersCount
					if strings.HasPrefix(sort, "donations_") {
						value = money[i].DonationsMinor
					}
					if *value == 0 {
						expectedZero = append(expectedZero, post.ID)
					} else {
						expectedPositive = append(expectedPositive, post.ID)
					}
				}
				expected := append(append([]uuid.UUID{}, expectedPositive...), expectedZero...)
				if strings.HasSuffix(sort, "_asc") {
					expected = append(append([]uuid.UUID{}, expectedZero...), expectedPositive...)
				}
				got := make([]uuid.UUID, 0)
				var period dto.StatisticsPeriod
				for n := 0; n < 10; n++ {
					page, err := uc.GetPostStatistics(context.Background(), &author, params)
					require.NoError(t, err)
					require.LessOrEqual(t, len(page.Items), 20)
					if n == 0 {
						period = page.Period
					} else {
						require.Equal(t, period, page.Period)
					}
					for _, item := range page.Items {
						got = append(got, item.ID)
						require.NotNil(t, item.DonationsMinor)
						require.NotNil(t, item.NewSubscribersCount)
						require.EqualValues(t, 2, *item.ViewsCount)
					}
					if page.NextCursor == nil {
						break
					}
					require.Len(t, page.Items, 20)
					params.Cursor = *page.NextCursor
					require.Less(t, n, 9, "pagination did not finish")
				}
				require.Equal(t, expected, got)
				client := uc.monetization.(*statisticsMoneyStub)
				require.Zero(t, client.byIDCalls)
				if query == "" {
					require.Len(t, client.positions, 3)
				}
			})
		}
	}
}

func TestPostStatisticsLocalPagination(t *testing.T) {
	for _, sort := range []string{"new", "old", "views_desc", "views_asc", "likes_desc", "likes_asc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, posts, _ := statisticsFixture(t)
			params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: sort}
			got := make([]uuid.UUID, 0)
			for {
				page, err := uc.GetPostStatistics(context.Background(), &author, params)
				require.NoError(t, err)
				for _, post := range page.Items {
					got = append(got, post.ID)
					require.NotNil(t, post.DonationsMinor)
				}
				if page.NextCursor == nil {
					break
				}
				params.Cursor = *page.NextCursor
				require.LessOrEqual(t, len(got), len(posts))
			}
			expected := make([]uuid.UUID, 0, len(posts))
			for _, post := range posts {
				expected = append(expected, post.ID)
			}
			if sort == "old" {
				for i, j := 0, len(expected)-1; i < j; i, j = i+1, j-1 {
					expected[i], expected[j] = expected[j], expected[i]
				}
			}
			require.Equal(t, expected, got)
		})
	}
}

func TestPostStatisticsCursorScope(t *testing.T) {
	uc, author, _, _ := statisticsFixture(t)
	params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: "new"}
	page, err := uc.GetPostStatistics(context.Background(), &author, params)
	require.NoError(t, err)
	require.NotNil(t, page.NextCursor)
	params.Cursor = *page.NextCursor
	broken := params
	broken.Cursor = "broken"
	_, err = uc.GetPostStatistics(context.Background(), &author, broken)
	require.ErrorIs(t, err, ErrValidation)

	other := uuid.New()
	_, err = uc.GetPostStatistics(context.Background(), &other, params)
	require.ErrorIs(t, err, ErrValidation)
}

func TestPostStatisticsAuthorizationAndErrors(t *testing.T) {
	uc, author, posts, _ := statisticsFixture(t)
	params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: "new"}
	uc.identity = statisticsIdentityStub{author: &identitycontracts.UserInfo{ID: author}}
	_, err := uc.GetPostStatistics(context.Background(), &author, params)
	require.ErrorIs(t, err, ErrForbidden)
	failure := errors.New("dependency failure")
	uc.identity = statisticsIdentityStub{err: failure}
	_, err = uc.GetPostStatistics(context.Background(), &author, params)
	require.ErrorIs(t, err, failure)
	uc, author, _, _ = statisticsFixture(t)
	uc.repo = statisticsRepositoryStub{err: failure}
	_, err = uc.GetPostStatistics(context.Background(), &author, params)
	require.ErrorIs(t, err, failure)
	uc.repo = statisticsRepositoryStub{posts: posts}
	uc.monetization = &statisticsMoneyStub{err: failure}
	_, err = uc.GetPostStatistics(context.Background(), &author, params)
	require.ErrorIs(t, err, failure)
}

func TestPostStatisticsCursorUsesCurrentQuery(t *testing.T) {
	uc, author, _, _ := statisticsFixture(t)
	params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: "new"}
	first, err := uc.GetPostStatistics(context.Background(), &author, params)
	require.NoError(t, err)
	require.NotNil(t, first.NextCursor)
	params.Cursor = *first.NextCursor
	params.Query = "match"
	second, err := uc.GetPostStatistics(context.Background(), &author, params)
	require.NoError(t, err)
	require.Equal(t, first.Period, second.Period)
	require.Len(t, second.Items, 6)
	for _, post := range second.Items {
		require.Equal(t, "match", post.Title)
	}
}

func TestPostStatisticsResponsePeriod(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   time.Time
	}{
		{"exclusive midnight", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)},
		{"partial current day", time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := newPostStatisticsPage(dto.StatisticsScope{
				AuthorID: uuid.New(), From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), To: tc.to,
			}, "UTC", nil, nil)
			require.NoError(t, err)
			require.Equal(t, dto.StatisticsPeriod{From: "2026-12-01", To: "2026-12-02"}, page.Period)
		})
	}
}

func TestPostStatisticsBeforeAuthorCreation(t *testing.T) {
	for _, sort := range []string{"new", "donations_asc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, _, _ := statisticsFixture(t)
			uc.repo, uc.monetization = nil, nil
			page, err := uc.GetPostStatistics(t.Context(), &author, dto.PostStatisticsParams{
				PeriodParams: statistics.PeriodParams{From: "2024-12-01", To: "2024-12-31", Timezone: "UTC"}, Sort: sort,
			})
			require.NoError(t, err)
			require.Equal(t, dto.StatisticsPeriod{From: "2024-12-01", To: "2024-12-31"}, page.Period)
			require.Equal(t, []dto.PostStatisticsItem{}, page.Items)
			require.Nil(t, page.NextCursor)
		})
	}
}

func TestPostStatisticsFinancialPageBoundary(t *testing.T) {
	for _, sort := range []string{"donations_asc", "donations_desc"} {
		for _, size := range []int{20, 21} {
			t.Run(fmt.Sprintf("%s/%d", sort, size), func(t *testing.T) {
				uc, author, posts, money := statisticsFixture(t)
				first, other := int64(100), int64(0)
				if sort == "donations_asc" {
					first, other = other, first
				}
				for i := range size {
					posts[i].Title = "found"
					money[i].DonationsMinor = &first
				}
				if size == 21 {
					money[20].DonationsMinor = &other
				}
				params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: sort, Query: "found"}
				page, err := uc.GetPostStatistics(t.Context(), &author, params)
				require.NoError(t, err)
				require.Len(t, page.Items, 20)
				if size == 20 {
					require.Nil(t, page.NextCursor)
					return
				}
				require.NotNil(t, page.NextCursor)
				params.Cursor = *page.NextCursor
				last, err := uc.GetPostStatistics(t.Context(), &author, params)
				require.NoError(t, err)
				require.Len(t, last.Items, 1)
				require.Nil(t, last.NextCursor)
				require.NotEqual(t, *page.Items[19].DonationsMinor, *last.Items[0].DonationsMinor)
			})
		}
	}
}

func TestPostStatisticsResumeAfterLastVisiblePost(t *testing.T) {
	for _, sort := range []string{"donations_asc", "subscribers_asc", "donations_desc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, posts, stats := statisticsFixture(t)
			client := uc.monetization.(*statisticsMoneyStub)
			params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: sort}
			amount, count, zero := int64(4200), int64(3), int64(0)
			for i := range stats {
				stats[i].DonationsMinor, stats[i].NewSubscribersCount = &amount, &count
				if strings.HasSuffix(sort, "_asc") {
					// В одной странице monetization есть и нулевые, и положительные значения.
					if i < 5 {
						stats[i].DonationsMinor, stats[i].NewSubscribersCount = &zero, &zero
					}
				} else {
					// Поиск пропускает первые пять строк первой страницы monetization.
					params.Query = "visible"
					if i >= 5 {
						posts[i].Title = "visible"
					}
				}
			}
			page, err := uc.GetPostStatistics(t.Context(), &author, params)
			require.NoError(t, err)
			require.Len(t, page.Items, 20)
			require.NotNil(t, page.NextCursor)
			params.Cursor = *page.NextCursor
			client.positions = nil
			client.byIDCalls = 0

			next, err := uc.GetPostStatistics(t.Context(), &author, params)
			require.NoError(t, err)
			require.NotEmpty(t, client.positions)
			value := amount
			if strings.HasPrefix(sort, "subscribers_") {
				value = count
			}
			require.Equal(t, &moneycontracts.PostStatisticsCursor{PostID: page.Items[19].ID, Value: value}, client.positions[0])
			require.Len(t, next.Items, 20)
			if strings.HasSuffix(sort, "_asc") {
				require.Len(t, client.positions, 1)
				require.Zero(t, client.byIDCalls)
				require.Equal(t, posts[20].ID, next.Items[0].ID)
			} else {
				require.Equal(t, posts[25].ID, next.Items[0].ID)
			}
		})
	}
}

func TestPostStatisticsSearchSkipsEntireBatch(t *testing.T) {
	for _, sort := range []string{"donations_desc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, posts, stats := statisticsFixture(t)
			amount, count := int64(4200), int64(3)
			for i := range stats {
				stats[i].DonationsMinor, stats[i].NewSubscribersCount = &amount, &count
			}
			posts[20].Title = "visible"
			page, err := uc.GetPostStatistics(t.Context(), &author, dto.PostStatisticsParams{
				PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: sort, Query: "visible",
			})
			require.NoError(t, err)
			require.Len(t, page.Items, 1)
			require.Equal(t, posts[20].ID, page.Items[0].ID)
			require.Nil(t, page.NextCursor)

			value := amount
			if sort == "subscribers_desc" {
				value = count
			}
			require.Equal(t, []*moneycontracts.PostStatisticsCursor{
				nil,
				{PostID: posts[19].ID, Value: value},
				{PostID: posts[39].ID, Value: value},
			}, uc.monetization.(*statisticsMoneyStub).positions)
		})
	}
}

func TestPostStatisticsFullPageWithoutSearch(t *testing.T) {
	for _, sort := range []string{"donations_desc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, posts, stats := statisticsFixture(t)
			client := uc.monetization.(*statisticsMoneyStub)
			amount, count := int64(4200), int64(3)
			for i := range stats {
				stats[i].DonationsMinor, stats[i].NewSubscribersCount = &amount, &count
			}

			params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: sort}
			page, err := uc.GetPostStatistics(t.Context(), &author, params)
			require.NoError(t, err)
			require.Len(t, page.Items, 20)
			require.NotNil(t, page.NextCursor)
			require.Len(t, client.positions, 1)
			require.Zero(t, client.byIDCalls)

			params.Cursor = *page.NextCursor
			next, err := uc.GetPostStatistics(t.Context(), &author, params)
			require.NoError(t, err)
			require.Len(t, next.Items, 20)
			require.Equal(t, posts[20].ID, next.Items[0].ID)
			require.Len(t, client.positions, 2)
			require.Equal(t, posts[19].ID, client.positions[1].PostID)
			require.Zero(t, client.byIDCalls)
		})
	}
}

func TestPostStatisticsAllZeroPages(t *testing.T) {
	for _, sort := range []string{"donations_asc", "donations_desc", "subscribers_asc", "subscribers_desc"} {
		t.Run(sort, func(t *testing.T) {
			uc, author, posts, stats := statisticsFixture(t)
			zero := int64(0)
			for i := range stats {
				stats[i].DonationsMinor, stats[i].NewSubscribersCount = &zero, &zero
			}
			client := uc.monetization.(*statisticsMoneyStub)
			params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: sort}
			for i, size := range []int{20, 20, 5} {
				page, err := uc.GetPostStatistics(t.Context(), &author, params)
				require.NoError(t, err)
				require.Len(t, page.Items, size)
				require.Len(t, client.positions, i+1)
				require.Zero(t, client.byIDCalls)
				for j, item := range page.Items {
					require.Equal(t, posts[i*20+j].ID, item.ID)
					require.Equal(t, &zero, item.DonationsMinor)
					require.Equal(t, &zero, item.NewSubscribersCount)
				}
				if size < 20 {
					require.Nil(t, page.NextCursor)
					break
				}
				require.NotNil(t, page.NextCursor)
				params.Cursor = *page.NextCursor
			}
		})
	}
}
