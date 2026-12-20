package handlers_test

import (
	"net/http"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestAuthorIncomeHTTP(t *testing.T) {
	r, uc := newRouter(t)
	author := uuid.New()
	period := dto.IncomePeriod{From: "2026-01-01", To: "2026-01-01"}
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
