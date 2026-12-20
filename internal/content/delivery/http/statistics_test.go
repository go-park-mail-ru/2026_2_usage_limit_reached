package handlers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http/mock_delivery_http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http/router"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPostStatisticsHTTPParametersAndResponse(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		params      dto.PostStatisticsParams
	}{
		{"defaults", "", dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: "donations_desc"}},
		{"custom period", "?from=2026-01-01&to=2026-01-01&timezone=Europe%2FMoscow&sort=likes_asc&q=%20тест%20&cursor=next", dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{From: "2026-01-01", To: "2026-01-01", Timezone: "Europe/Moscow"}, Sort: "likes_asc", Query: "тест", Cursor: "next"}},
		{"all time", "?period=all&sort=subscribers_desc", dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "all", Timezone: "UTC"}, Sort: "subscribers_desc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc := mock_delivery_http.NewMockContentUsecase(t)
			author, postID, coverID := uuid.New(), uuid.New(), uuid.New()
			zero := int64(0)
			publishedAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
			next := "next-page"
			page := &dto.PostStatisticsPage{Period: dto.StatisticsPeriod{From: "2026-01-01", To: "2026-01-01"}, Currency: "RUB", NextCursor: &next, Items: []dto.PostStatisticsItem{{ID: postID, Title: "Пост", CoverMediaID: &coverID, PublishedAt: &publishedAt, DonationsMinor: &zero}}}
			uc.EXPECT().GetPostStatistics(mock.Anything, &author, tc.params).Return(page, nil).Once()
			handler := handlers.NewStatisticsHandler(uc, testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
			rec := httptest.NewRecorder()
			handler.GetPostStatistics(rec, newRequest(http.MethodGet, "/profile/me/statistics/posts"+tc.query, "", &author))
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			var got dto.PostStatisticsPage
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, page.Period, got.Period)
			require.Equal(t, "RUB", got.Currency)
			require.Equal(t, &next, got.NextCursor)
			require.Len(t, got.Items, 1)
			require.Equal(t, postID, got.Items[0].ID)
			require.Equal(t, &publishedAt, got.Items[0].PublishedAt)
			require.Equal(t, &zero, got.Items[0].DonationsMinor)
			require.Nil(t, got.Items[0].NewSubscribersCount)
			require.Nil(t, got.Items[0].ViewsCount)
			require.Nil(t, got.Items[0].LikesCount)
			require.Equal(t, attachmentBase+"/"+coverID.String(), *got.Items[0].CoverURL)
			require.NotContains(t, rec.Body.String(), "cover_media_id")
		})
	}
}

func TestPostStatisticsHTTPValidation(t *testing.T) {
	for _, query := range []string{
		"?period=week",
		"?from=2026-01-01",
		"?to=2026-01-01",
		"?from=2026-02-30&to=2026-03-01",
		"?from=2026-01-02&to=2026-01-01",
		"?period=7d&from=2026-01-01&to=2026-01-02",
		"?from=2100-01-01&to=2100-01-02",
		"?timezone=bad_timezone",
		"?sort=popular",
		"?q=я",
		"?q=" + strings.Repeat("a", 65),
	} {
		t.Run(query, func(t *testing.T) {
			uc := mock_delivery_http.NewMockContentUsecase(t)
			handler := handlers.NewStatisticsHandler(uc, testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
			author := uuid.New()
			rec := httptest.NewRecorder()
			handler.GetPostStatistics(rec, newRequest(http.MethodGet, "/profile/me/statistics/posts"+query, "", &author))
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.JSONEq(t, `{"error":"bad request"}`, rec.Body.String())
		})
	}
}

func TestPostStatisticsHTTPUnauthorized(t *testing.T) {
	zero := uuid.Nil
	for _, userID := range []*uuid.UUID{nil, &zero} {
		uc := mock_delivery_http.NewMockContentUsecase(t)
		handler := handlers.NewStatisticsHandler(uc, testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
		rec := httptest.NewRecorder()
		handler.GetPostStatistics(rec, newRequest(http.MethodGet, "/profile/me/statistics/posts", "", userID))
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	}
}

func TestPostStatisticsHTTPUsecaseErrors(t *testing.T) {
	for _, tc := range []struct {
		cause error
		code  int
	}{
		{contentuc.ErrUnauthorized, http.StatusUnauthorized},
		{contentuc.ErrForbidden, http.StatusForbidden},
		{contentuc.ErrValidation, http.StatusBadRequest},
		{errors.New("private detail"), http.StatusInternalServerError},
	} {
		t.Run(tc.cause.Error(), func(t *testing.T) {
			uc := mock_delivery_http.NewMockContentUsecase(t)
			author := uuid.New()
			uc.EXPECT().GetPostStatistics(mock.Anything, &author, mock.Anything).Return(nil, tc.cause).Once()
			handler := handlers.NewStatisticsHandler(uc, testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
			rec := httptest.NewRecorder()
			handler.GetPostStatistics(rec, newRequest(http.MethodGet, "/profile/me/statistics/posts", "", &author))
			require.Equal(t, tc.code, rec.Code)
			require.NotContains(t, rec.Body.String(), "private detail")
		})
	}
}

func TestPostStatisticsHTTPRoute(t *testing.T) {
	uc := mock_delivery_http.NewMockContentUsecase(t)
	author := uuid.New()
	uc.EXPECT().GetPostStatistics(mock.Anything, &author, mock.Anything).Return(&dto.PostStatisticsPage{Currency: "RUB", Items: []dto.PostStatisticsItem{}}, nil).Once()
	public, private := mux.NewRouter(), mux.NewRouter()
	valid, logger := testutils.SetupValidator(), testutils.SetupLogger()
	router.RegisterRoutes(public, private, router.Router{
		Post:        handlers.NewPostHandler(uc, valid, logger, attachmentBase),
		Attachments: handlers.NewAttachmentsHandler(uc, valid, logger, attachmentBase),
		Statistics:  handlers.NewStatisticsHandler(uc, valid, logger, attachmentBase),
	})
	request := newRequest(http.MethodGet, "/profile/me/statistics/posts", "", &author)
	rec := serve(private, request)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"items":[]`)
	require.Contains(t, rec.Body.String(), `"next_cursor":null`)
	publicRec := serve(public, request)
	require.Equal(t, http.StatusNotFound, publicRec.Code)
}

func TestPostStatisticsHTTPSorts(t *testing.T) {
	for _, sort := range []string{"new", "old", "views_desc", "views_asc", "likes_desc", "likes_asc", "donations_desc", "donations_asc", "subscribers_desc", "subscribers_asc"} {
		t.Run(sort, func(t *testing.T) {
			uc := mock_delivery_http.NewMockContentUsecase(t)
			author := uuid.New()
			params := dto.PostStatisticsParams{PeriodParams: statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, Sort: sort}
			uc.EXPECT().GetPostStatistics(mock.Anything, &author, params).Return(&dto.PostStatisticsPage{Currency: "RUB", Items: []dto.PostStatisticsItem{}}, nil).Once()
			handler := handlers.NewStatisticsHandler(uc, testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
			rec := httptest.NewRecorder()
			handler.GetPostStatistics(rec, newRequest(http.MethodGet, "/profile/me/statistics/posts?sort="+sort, "", &author))
			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}
