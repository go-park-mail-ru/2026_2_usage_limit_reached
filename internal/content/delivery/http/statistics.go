package handlers

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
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
