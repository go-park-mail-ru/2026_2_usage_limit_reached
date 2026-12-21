package handlers_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestAuthorIncomeHTTP(t *testing.T) {
	r, uc := newRouter(t)
	author := uuid.New()
	period := dto.StatisticsPeriod{From: "2026-01-01", To: "2026-01-01"}
	zero := int64(0)
	params := statistics.PeriodParams{From: period.From, To: period.To, Timezone: "Europe/Moscow"}
	uc.EXPECT().GetAuthorIncome(mock.Anything, author, params).Return(&dto.AuthorIncome{
		Period: period, GroupBy: "day", Currency: "RUB",
		Totals:          dto.IncomeAmounts{DonationsMinor: &zero},
		DonationSources: &dto.DonationSources{},
		Points:          []dto.IncomePoint{{From: period.From, To: period.To, IncomeAmounts: dto.IncomeAmounts{DonationsMinor: &zero}}},
	}, nil).Once()

	rec := serve(r, newRequest(http.MethodGet, "/profile/me/statistics/income?from=2026-01-01&to=2026-01-01&timezone=Europe%2FMoscow", "", &author))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.JSONEq(t, `{
		"period":{"from":"2026-01-01","to":"2026-01-01"},
		"group_by":"day","currency":"RUB",
		"totals":{"subscriptions_minor":null,"donations_minor":0},
		"donation_sources":{"posts_minor":0,"profile_minor":0},
		"points":[{"from":"2026-01-01","to":"2026-01-01","subscriptions_minor":null,"donations_minor":0}]
	}`, rec.Body.String())
}

func TestAuthorIncomeHTTPDefaultsAndErrors(t *testing.T) {
	const path = "/profile/me/statistics/income"
	author := uuid.New()
	r, uc := newRouter(t)
	params := statistics.PeriodParams{Period: "30d", Timezone: "UTC"}
	uc.EXPECT().GetAuthorIncome(mock.Anything, author, params).Return(nil, usecase.ErrForbidden).Once()
	require.Equal(t, http.StatusForbidden, serve(r, newRequest(http.MethodGet, path, "", &author)).Code)
	require.Equal(t, http.StatusUnauthorized, serve(r, newRequest(http.MethodGet, path, "", nil)).Code)
	for _, query := range []string{"?period=week", "?from=2026-01-01", "?timezone=bad_timezone", "?period=all&from=2026-01-01&to=2026-01-02"} {
		require.Equal(t, http.StatusBadRequest, serve(r, newRequest(http.MethodGet, path+query, "", &author)).Code)
	}
}

func TestAuthorSubscribersStatisticsHTTP(t *testing.T) {
	const path = "/profile/me/statistics/subscribers"
	r, uc := newRouter(t)
	author := uuid.New()
	params := statistics.PeriodParams{From: "2025-01-01", To: "2025-01-01", Timezone: "Europe/Moscow"}
	uc.EXPECT().GetAuthorSubscribersStatistics(mock.Anything, author, params).Return(&dto.AuthorSubscribersStatistics{
		Period: dto.StatisticsPeriod{From: params.From, To: params.To}, GroupBy: "day",
		ActiveAtEnd: new(int64(0)), ActiveChange: new(int64(-1)), NewSubscriptionsCount: new(int64(0)),
		Tiers:  []dto.SubscriberTier{{ID: uuid.Nil, Name: "A", Status: "archived", ActiveChange: -1}},
		Points: []dto.SubscriberPoint{{From: params.From, To: params.To, ActiveCount: new(int64(0)), ByTier: map[string]int64{uuid.Nil.String(): 0}}},
	}, nil).Once()
	rec := serve(r, newRequest(http.MethodGet, path+"?from=2025-01-01&to=2025-01-01&timezone=Europe%2FMoscow", "", &author))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.JSONEq(t, `{
		"period":{"from":"2025-01-01","to":"2025-01-01"},"group_by":"day",
		"active_at_end":0,"active_change":-1,"new_subscriptions_count":0,
		"tiers":[{"id":"00000000-0000-0000-0000-000000000000","name":"A","status":"archived","active_at_end":0,"active_change":-1}],
		"points":[{"from":"2025-01-01","to":"2025-01-01","active_count":0,"by_tier":{"00000000-0000-0000-0000-000000000000":0}}]
	}`, rec.Body.String())

	uc.EXPECT().GetAuthorSubscribersStatistics(mock.Anything, author, statistics.PeriodParams{Period: "30d", Timezone: "UTC"}).Return(nil, usecase.ErrForbidden).Once()
	require.Equal(t, http.StatusForbidden, serve(r, newRequest(http.MethodGet, path, "", &author)).Code)
	require.Equal(t, http.StatusUnauthorized, serve(r, newRequest(http.MethodGet, path, "", nil)).Code)
	require.Equal(t, http.StatusBadRequest, serve(r, newRequest(http.MethodGet, path+"?period=week", "", &author)).Code)
}

func TestActiveSubscribersHTTP(t *testing.T) {
	const path = "/profile/me/statistics/subscribers/active"
	r, uc := newRouter(t)
	author := uuid.New()
	reader, tier := uuid.New(), uuid.New()
	params := dto.ActiveSubscribersParams{Sort: "tier_desc", Query: "Марта  Ким", Cursor: "next"}
	uc.EXPECT().GetActiveSubscribers(mock.Anything, author, params).Return(&dto.ActiveSubscribersPage{
		Items: []dto.ActiveSubscriber{{
			User:         dto.SubscriberUser{ID: reader, Username: "martakim", Nickname: "Марта  Ким"},
			Tier:         dto.SubscriptionTierReference{ID: tier, Name: "A", Status: "archived"},
			SubscribedAt: time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC), PriceMinor: 15000,
		}},
	}, nil).Once()
	rec := serve(r, newRequest(http.MethodGet, path+"?sort=tier_desc&q=%C2%85Марта++Ким%20&cursor=next", "", &author))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"items":[{
		"user":{"id":"`+reader.String()+`","username":"martakim","nickname":"Марта  Ким"},
		"tier":{"id":"`+tier.String()+`","name":"A","status":"archived"},
		"subscribed_at":"2025-02-01T10:00:00Z"}],"next_cursor":null}`, rec.Body.String())

	params = dto.ActiveSubscribersParams{Sort: "new"}
	uc.EXPECT().GetActiveSubscribers(mock.Anything, author, params).Return(&dto.ActiveSubscribersPage{Items: []dto.ActiveSubscriber{}}, nil).Once()
	rec = serve(r, newRequest(http.MethodGet, path+"?q=%20&period=year", "", &author))
	require.JSONEq(t, `{"items":[],"next_cursor":null}`, rec.Body.String())
	require.Equal(t, http.StatusUnauthorized, serve(r, newRequest(http.MethodGet, path, "", nil)).Code)
	uc.EXPECT().GetActiveSubscribers(mock.Anything, author, params).Return(nil, usecase.ErrForbidden).Once()
	rec = serve(r, newRequest(http.MethodGet, path, "", &author))
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.JSONEq(t, `{"error":"author_required"}`, rec.Body.String())
	params.Cursor = "broken"
	uc.EXPECT().GetActiveSubscribers(mock.Anything, author, params).Return(nil, cursor.ErrInvalidCursor).Once()
	for query, code := range map[string]string{
		"?sort=age": "invalid_sort", "?q=я": "invalid_query", "?q=" + strings.Repeat("я", 65): "invalid_query", "?cursor=broken": "invalid_cursor",
	} {
		rec = serve(r, newRequest(http.MethodGet, path+query, "", &author))
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, `{"error":"`+code+`"}`, rec.Body.String())
	}
}
