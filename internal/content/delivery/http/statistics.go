package handlers

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
)

const (
	periodField   = "period"
	fromField     = "from"
	toField       = "to"
	timezoneField = "timezone"

	defaultStatisticsPeriod   = "30d"
	defaultStatisticsTimezone = "UTC"
	defaultPostStatisticsSort = dto.PostStatisticsSortDonationsDesc
)

type StatisticsHandler struct {
	uc             ContentUsecase
	validator      *validator.Validator
	logger         *slog.Logger
	attachmentBase string
}

func NewStatisticsHandler(uc ContentUsecase, validator *validator.Validator, logger *slog.Logger, attachmentBase string) *StatisticsHandler {
	return &StatisticsHandler{
		uc:             uc,
		validator:      validator,
		logger:         logger,
		attachmentBase: attachmentBase,
	}
}

func (h *StatisticsHandler) AddPostView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	postID, err := getPostID(r)
	if err != nil {
		handleError(ctx, h.logger, w, "add post view", fmt.Errorf("invalid post id: %w: %w", validator.ErrValidation, err))
		return
	}

	userID := util.GetUserIDFromContext(ctx)

	if err := h.uc.CreatePostView(ctx, userID, postID); err != nil {
		handleError(ctx, h.logger, w, "add post view", fmt.Errorf("failed to create post view: %w", err))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GetPostStatistics возвращает статистику постов текущего автора.
// @Summary Статистика постов автора
// @Tags statistics
// @Produce json
// @Param period query string false "Период" Enums(7d, 30d, year, all) default(30d)
// @Param from query string false "Начало своего периода (YYYY-MM-DD)"
// @Param to query string false "Конец своего периода включительно (YYYY-MM-DD)"
// @Param timezone query string false "Часовой пояс IANA" default(UTC)
// @Param sort query string false "Сортировка" Enums(new, old, donations_desc, donations_asc, subscribers_desc, subscribers_asc, views_desc, views_asc, likes_desc, likes_asc) default(donations_desc)
// @Param q query string false "Поиск по названию поста"
// @Param cursor query string false "Курсор следующей страницы"
// @Success 200 {object} dto.PostStatisticsPage
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/statistics/posts [get]
func (h *StatisticsHandler) GetPostStatistics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")

	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}

	params := postStatisticsParams(r.URL.Query())
	if err := params.Validate(h.validator); err != nil {
		handleError(ctx, h.logger, w, "get post statistics", err)
		return
	}

	page, err := h.uc.GetPostStatistics(ctx, userID, params)
	if err != nil {
		handleError(ctx, h.logger, w, "get post statistics", err)
		return
	}
	for i := range page.Items {
		if page.Items[i].CoverMediaID != nil {
			coverURL := attachmentURL(h.attachmentBase, *page.Items[i].CoverMediaID)
			page.Items[i].CoverURL = &coverURL
		}
	}
	response.WriteJSON(w, http.StatusOK, page)
}

func postStatisticsParams(query url.Values) dto.PostStatisticsParams {
	params := dto.PostStatisticsParams{
		Period:   query.Get(periodField),
		From:     query.Get(fromField),
		To:       query.Get(toField),
		Timezone: query.Get(timezoneField),
		Sort:     query.Get(sortField),
		Query:    strings.TrimSpace(query.Get(queryField)),
		Cursor:   query.Get(cursorField),
	}
	if params.Period == "" && params.From == "" && params.To == "" {
		params.Period = defaultStatisticsPeriod
	}
	if params.Timezone == "" {
		params.Timezone = defaultStatisticsTimezone
	}
	if params.Sort == "" {
		params.Sort = defaultPostStatisticsSort
	}
	return params
}
