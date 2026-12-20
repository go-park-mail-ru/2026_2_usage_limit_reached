package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
)

func handleError(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, action string, err error) {
	logError(ctx, logger, action, err)

	switch {
	case errors.Is(err, usecase.ErrInvalidFilter):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_filter"})
	case errors.Is(err, usecase.ErrInvalidCursor):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_cursor"})
	case errors.Is(err, usecase.ErrNotificationNotFound):
		response.WriteJSON(w, http.StatusNotFound, response.ErrorResponse{Error: "notification_not_found"})
	case errors.Is(err, dto.ErrInvalidSettingsRequest), errors.Is(err, usecase.ErrInvalidSettings):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_notification_settings"})
	default:
		response.ErrorInternal(w)
	}
}

func logError(ctx context.Context, logger *slog.Logger, action string, err error) {
	if logger == nil {
		return
	}

	logger.ErrorContext(ctx, "notification http error",
		slog.String("handler", action),
		slog.String("error", err.Error()),
	)
}
