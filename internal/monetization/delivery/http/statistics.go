package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
)

const (
	sortField  = "sort"
	queryField = "q"
)

type StatisticsHandler struct {
	uc        MonetizationUsecase
	validator *validator.Validator
	logger    *slog.Logger
}

func NewStatisticsHandler(uc MonetizationUsecase, v *validator.Validator, logger *slog.Logger) *StatisticsHandler {
	return &StatisticsHandler{uc: uc, validator: v, logger: logger}
}

// GetAuthorIncome возвращает доход текущего автора за период.
// @Summary Доход автора
// @Tags statistics
// @Security CookieAuth
// @Produce json
// @Param period query string false "Период" Enums(7d, 30d, year, all) default(30d)
// @Param from query string false "Начало своего периода (YYYY-MM-DD)"
// @Param to query string false "Конец своего периода включительно (YYYY-MM-DD)"
// @Param timezone query string false "Часовой пояс IANA" default(UTC)
// @Success 200 {object} dto.AuthorIncome
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/statistics/income [get]
func (h *StatisticsHandler) GetAuthorIncome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")

	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}

	params := statistics.ParsePeriod(r.URL.Query())
	if err := params.Validate(h.validator); err != nil {
		handleError(ctx, h.logger, w, "get author income", err)
		return
	}

	income, err := h.uc.GetAuthorIncome(ctx, *userID, params)
	if err != nil {
		handleError(ctx, h.logger, w, "get author income", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, income)
}

// GetAuthorSubscribersStatistics возвращает динамику подписчиков автора за период.
// @Summary Динамика подписчиков автора
// @Tags statistics
// @Security CookieAuth
// @Produce json
// @Param period query string false "Период" Enums(7d, 30d, year, all) default(30d)
// @Param from query string false "Начало своего периода (YYYY-MM-DD)"
// @Param to query string false "Конец своего периода включительно (YYYY-MM-DD)"
// @Param timezone query string false "Часовой пояс IANA" default(UTC)
// @Success 200 {object} dto.AuthorSubscribersStatistics
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/statistics/subscribers [get]
func (h *StatisticsHandler) GetAuthorSubscribersStatistics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")

	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}

	params := statistics.ParsePeriod(r.URL.Query())
	if err := params.Validate(h.validator); err != nil {
		handleError(ctx, h.logger, w, "get author subscriber statistics", err)
		return
	}

	result, err := h.uc.GetAuthorSubscribersStatistics(ctx, *userID, params)
	if err != nil {
		handleError(ctx, h.logger, w, "get author subscriber statistics", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// GetActiveSubscribers возвращает текущих подписчиков автора.
// @Summary Активные подписчики автора
// @Tags statistics
// @Security CookieAuth
// @Produce json
// @Param sort query string false "Сортировка" Enums(new, old, tier_asc, tier_desc) default(new)
// @Param q query string false "Поиск по имени и нику"
// @Param cursor query string false "Курсор следующей страницы"
// @Success 200 {object} dto.ActiveSubscribersPage
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/statistics/subscribers/active [get]
func (h *StatisticsHandler) GetActiveSubscribers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}

	query := r.URL.Query()
	params := dto.ActiveSubscribersParams{
		Query:  strings.TrimSpace(query.Get(queryField)),
		Sort:   query.Get(sortField),
		Cursor: query.Get(cursorFiled),
	}
	if params.Sort == "" {
		params.Sort = dto.SubscriberSortNew
	}
	if err := params.Validate(h.validator); err != nil {
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: err.Error()})
		return
	}

	page, err := h.uc.GetActiveSubscribers(ctx, *userID, params)
	switch {
	case errors.Is(err, cursor.ErrInvalidCursor):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_cursor"})
	case errors.Is(err, usecase.ErrForbidden):
		response.WriteJSON(w, http.StatusForbidden, response.ErrorResponse{Error: "author_required"})
	case err != nil:
		handleError(ctx, h.logger, w, "get active subscribers", err)
	default:
		response.WriteJSON(w, http.StatusOK, page)
	}
}
