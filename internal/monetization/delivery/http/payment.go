package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type PaymentHandler struct {
	uc     MonetizationUsecase
	logger *slog.Logger
}

func NewPaymentHandler(uc MonetizationUsecase, logger *slog.Logger) *PaymentHandler {
	return &PaymentHandler{uc: uc, logger: logger}
}

func (h *PaymentHandler) GetPayment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	orderID, err := uuid.Parse(mux.Vars(r)["payment_order_id"])
	if err != nil {
		handleError(ctx, h.logger, w, "get payment", fmt.Errorf("invalid payment order id: %w", validator.ErrValidation))
		return
	}
	result, err := h.uc.GetPayment(ctx, *userID, orderID)
	if err != nil {
		handleError(ctx, h.logger, w, "get payment", err)
		return
	}
	if result == nil {
		logError(ctx, h.logger, "get payment", errors.New("usecase returned empty payment"))
		response.ErrorInternal(w)
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}
