package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type FeedUsecase interface {
	GetUnreadCount(context.Context, uuid.UUID) (*dto.UnreadCountResponse, error)
	ListNotifications(context.Context, dto.FeedRequest) (*dto.FeedPage, error)
	MarkRead(context.Context, uuid.UUID, uuid.UUID, string) (*dto.ReadNotificationResponse, error)
	MarkAllRead(context.Context, uuid.UUID, string) (*dto.ReadAllNotificationsResponse, error)
}

type FeedHandler struct {
	feed   FeedUsecase
	logger *slog.Logger
}

func NewFeedHandler(feed FeedUsecase, logger *slog.Logger) *FeedHandler {
	if logger == nil {
		logger = slog.Default()
	}

	return &FeedHandler{feed: feed, logger: logger}
}

// MarkRead отмечает уведомление прочитанным.
// @Summary Отметить уведомление прочитанным
// @Tags notifications
// @Produce json
// @Security CookieAuth
// @Param id path string true "ID уведомления"
// @Param category query string false "Категория счётчика"
// @Param X-CSRF-Token header string true "Токен из GET /csrf"
// @Success 200 {object} dto.ReadNotificationResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications/{id}/read [post]
func (h *FeedHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}
	category, err := parseCategory(r.URL.Query())
	if err != nil {
		handleError(r.Context(), h.logger, w, "mark notification read", err)
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		handleError(r.Context(), h.logger, w, "mark notification read", usecase.ErrNotificationNotFound)
		return
	}
	result, err := h.feed.MarkRead(r.Context(), user.ID, id, category)
	if err != nil {
		handleError(r.Context(), h.logger, w, "mark notification read", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// MarkAllRead отмечает уведомления прочитанными.
// @Summary Отметить все уведомления прочитанными
// @Tags notifications
// @Produce json
// @Security CookieAuth
// @Param category query string false "Категория уведомлений"
// @Param X-CSRF-Token header string true "Токен из GET /csrf"
// @Success 200 {object} dto.ReadAllNotificationsResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications/read-all [post]
func (h *FeedHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}
	category, err := parseCategory(r.URL.Query())
	if err != nil {
		handleError(r.Context(), h.logger, w, "mark notifications read", err)
		return
	}
	result, err := h.feed.MarkAllRead(r.Context(), user.ID, category)
	if err != nil {
		handleError(r.Context(), h.logger, w, "mark notifications read", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// ListNotifications возвращает страницу уведомлений.
// @Summary Лента уведомлений
// @Tags notifications
// @Produce json
// @Security CookieAuth
// @Param status query string false "all или unread"
// @Param category query string false "Категория уведомлений"
// @Param cursor query string false "Курсор предыдущей страницы"
// @Success 200 {object} dto.FeedResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications [get]
func (h *FeedHandler) ListNotifications(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}
	req, err := parseFeedRequest(r.URL.Query(), user.ID)
	if err != nil {
		handleError(r.Context(), h.logger, w, "list notifications", err)
		return
	}
	page, err := h.feed.ListNotifications(r.Context(), req)
	if err != nil {
		handleError(r.Context(), h.logger, w, "list notifications", err)
		return
	}
	next, err := NotificationCursor.Encode(page.Next)
	if err != nil {
		handleError(r.Context(), h.logger, w, "encode notification cursor", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, dto.FeedResponse{Items: page.Items, NextCursor: next, UnreadCount: page.UnreadCount})
}

// GetUnreadCount возвращает число непрочитанных уведомлений всех категорий.
// @Summary Общий счётчик непрочитанных уведомлений
// @Tags notifications
// @Produce json
// @Security CookieAuth
// @Success 200 {object} dto.UnreadCountResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications/unread-count [get]
func (h *FeedHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}

	count, err := h.feed.GetUnreadCount(r.Context(), user.ID)
	if err != nil {
		handleError(r.Context(), h.logger, w, "get unread count", err)
		return
	}
	response.WriteJSON(w, http.StatusOK, count)
}
