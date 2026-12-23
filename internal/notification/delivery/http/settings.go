package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
)

type SettingsUsecase interface {
	GetSettings(context.Context, uuid.UUID) (*dto.SettingsResponse, error)
	SaveSettings(context.Context, uuid.UUID, dto.SettingsRequest) (*dto.SettingsResponse, error)
}

type SettingsHandler struct {
	settings SettingsUsecase
	logger   *slog.Logger
}

func NewSettingsHandler(settings SettingsUsecase, logger *slog.Logger) *SettingsHandler {
	if logger == nil {
		logger = slog.Default()
	}

	return &SettingsHandler{settings: settings, logger: logger}
}

// GetSettings возвращает полные настройки уведомлений.
// @Summary Получить настройки уведомлений
// @Tags notifications
// @Produce json
// @Security CookieAuth
// @Success 200 {object} dto.SettingsResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications/settings [get]
func (h *SettingsHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}

	settings, err := h.settings.GetSettings(r.Context(), user.ID)
	if err != nil {
		handleError(r.Context(), h.logger, w, "get settings", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, settings)
}

// PutSettings сохраняет полный объект настроек уведомлений.
// @Summary Сохранить настройки уведомлений
// @Tags notifications
// @Accept json
// @Produce json
// @Description Принимает полный объект настроек размером до 1 МиБ.
// @Security CookieAuth
// @Param X-CSRF-Token header string true "Токен из GET /csrf"
// @Param request body dto.SettingsRequest true "Полные настройки"
// @Success 200 {object} dto.SettingsResponse
// @Failure 400 {object} response.ErrorResponse "invalid_notification_settings: неверное, неполное или слишком большое тело"
// @Failure 401 {object} response.ErrorResponse
// @Failure 403 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /notifications/settings [put]
func (h *SettingsHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}

	var request dto.SettingsRequest
	defer r.Body.Close()
	if err := response.DecodeJSON(w, r, &request); err != nil {
		handleError(r.Context(), h.logger, w, "put settings",
			fmt.Errorf("decode settings: %w: %w", dto.ErrInvalidSettingsRequest, err))
		return
	}
	if err := request.Validate(); err != nil {
		handleError(r.Context(), h.logger, w, "put settings", err)
		return
	}

	saved, err := h.settings.SaveSettings(r.Context(), user.ID, request)
	if err != nil {
		handleError(r.Context(), h.logger, w, "put settings", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, saved)
}
