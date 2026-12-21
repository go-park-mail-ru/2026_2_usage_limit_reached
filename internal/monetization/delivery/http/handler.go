package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	donationusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
)

const (
	limitField   = "limit"
	cursorFiled  = "cursor"
	defaultLimit = 20
	maxLimit     = 50
)

type MonetizationUsecase interface {
	GetAuthorIncome(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (*dto.AuthorIncome, error)
	GetAuthorSubscribersStatistics(ctx context.Context, authorID uuid.UUID, params statistics.PeriodParams) (*dto.AuthorSubscribersStatistics, error)
	GetActiveSubscribers(ctx context.Context, authorID uuid.UUID, params dto.ActiveSubscribersParams) (*dto.ActiveSubscribersPage, error)
	GetAuthorBalance(ctx context.Context, authorID uuid.UUID) (*dto.AuthorBalance, error)
	CreateAuthorPayout(ctx context.Context, authorID uuid.UUID, req dto.CreatePayoutRequest) (*dto.PayoutResponse, error)
	GetPayoutSettings(ctx context.Context, authorID uuid.UUID) (*dto.PayoutSettings, error)
	BindPayoutMethod(ctx context.Context, authorID uuid.UUID, req dto.BindPayoutMethodRequest) error
	RevokePayoutMethod(ctx context.Context, authorID uuid.UUID) error
	GetAuthorPayouts(ctx context.Context, authorID uuid.UUID, limit int) (*dto.PayoutListResponse, error)
	HandleYooKassaWebhook(ctx context.Context, eventKind, paymentID string) error
	GetPayment(ctx context.Context, payerID, orderID uuid.UUID) (*dto.PaymentResult, error)

	Donate(ctx context.Context, payerID uuid.UUID, donationReq dto.CreateDonationRequest) (*dto.SentDonation, error)
	GetSentDonations(ctx context.Context, payerID uuid.UUID, cursor *dto.DonationCursor, limit int) (*dto.DonationPage, error)
	GetReceivedDonations(ctx context.Context, payerID uuid.UUID, cursor *dto.DonationCursor, limit int) (*dto.DonationPage, error)

	GetMySubscriptionTiers(ctx context.Context, authorID uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) (*dto.SubscriptionTierPage, error)
	CreateSubscriptionTier(ctx context.Context, authorID uuid.UUID, req dto.CreateSubscriptionTierRequest) (*dto.SubscriptionTier, error)
	UpdateSubscriptionTier(ctx context.Context, authorID, tierID uuid.UUID, req dto.UpdateSubscriptionTierRequest) (*dto.SubscriptionTier, error)
	GetSubscriptionOptions(ctx context.Context, readerID, authorID uuid.UUID, postID *uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) (*dto.SubscriptionTierPage, error)
	CreateSubscription(ctx context.Context, readerID uuid.UUID, req dto.CreateSubscriptionRequest) (*dto.SubscriptionPurchaseResult, error)
}

func handleError(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, action string, err error) {
	logError(ctx, logger, action, err)

	switch {
	case errors.Is(err, dto.ErrInsufficientBalance):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "insufficient_balance"})
	case errors.Is(err, dto.ErrPayoutMethodRequired):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "payout_method_required"})
	case errors.Is(err, dto.ErrInvalidTierName):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_name"})
	case errors.Is(err, models.ErrSubscriptionTierNameTaken):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_name"})
	case errors.Is(err, dto.ErrInvalidTierDescription):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_description"})
	case errors.Is(err, dto.ErrInvalidTierPrice):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_price"})
	case errors.Is(err, models.ErrSubscriptionTierPriceTaken):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "tier_price_taken"})
	case errors.Is(err, models.ErrSubscriptionTierPriceOutOfOrder):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "tier_price_out_of_order"})
	case errors.Is(err, models.ErrSubscriptionTierArchived):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "tier_archived"})
	case errors.Is(err, models.ErrSubscriptionTierNotFound):
		response.WriteJSON(w, http.StatusNotFound, response.ErrorResponse{Error: "tier_not_found"})
	case errors.Is(err, models.ErrSubscriptionTargetNotFound):
		response.WriteJSON(w, http.StatusNotFound, response.ErrorResponse{Error: "subscription_target_not_found"})
	case errors.Is(err, models.ErrSelfSubscription):
		response.WriteJSON(w, http.StatusForbidden, response.ErrorResponse{Error: "own_author_subscription"})
	case errors.Is(err, models.ErrSubscriptionTierUnavailable):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "subscription_tier_unavailable"})
	case errors.Is(err, models.ErrSubscriptionPriceChanged):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "subscription_price_changed"})
	case errors.Is(err, models.ErrSubscriptionChanged):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "subscription_changed"})
	case errors.Is(err, models.ErrSubscriptionPostAccessChanged):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "post_access_changed"})
	case errors.Is(err, models.ErrIdempotencyKeyReused):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "request_key_conflict"})
	case errors.Is(err, donationusecase.ErrForbidden):
		response.ErrorForbidden(w)
	case errors.Is(err, donationusecase.ErrNotFound):
		response.ErrorNotFound(w)
	case errors.Is(err, validator.ErrValidation), errors.Is(err, donationusecase.ErrValidation):
		response.ErrorBadRequest(w)
	case errors.Is(err, donationusecase.ErrConflict):
		response.ErrorConflict(w)
	default:
		response.ErrorInternal(w)
	}
}

func logError(ctx context.Context, logger *slog.Logger, action string, err error) {
	if logger == nil {
		return
	}

	logger.ErrorContext(ctx, "monetization http error",
		slog.String("handler", action),
		slog.String("error", err.Error()),
	)
}
