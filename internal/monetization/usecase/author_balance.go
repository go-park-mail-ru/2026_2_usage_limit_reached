package usecase

import (
	"context"
	"errors"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
)

func (uc *MonetizationUsecase) GetAuthorBalance(ctx context.Context, authorID uuid.UUID) (*dto.AuthorBalance, error) {
	if authorID == uuid.Nil {
		return nil, ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "get author balance"); err != nil {
		return nil, err
	}

	balance, err := uc.payoutRepo.GetAuthorBalance(ctx, authorID)
	if err != nil {
		return nil, mapRepoError("get author balance", err)
	}
	if balance == nil {
		return nil, errors.New("empty author balance")
	}
	return balance, nil
}

func (uc *MonetizationUsecase) CreateAuthorPayout(ctx context.Context, authorID uuid.UUID, req dto.CreatePayoutRequest) (*dto.PayoutResponse, error) {
	if authorID == uuid.Nil {
		return nil, ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "request author withdrawal"); err != nil {
		return nil, err
	}

	order, err := uc.payoutRepo.CreatePayoutOrder(ctx, authorID, uc.payoutConfig.GatewayID, req)
	if err != nil {
		return nil, mapRepoError("request author withdrawal", err)
	}
	if order == nil {
		return nil, errors.New("empty author payout")
	}
	return payoutResponse(order), nil
}

func payoutResponse(o *models.PayoutOrder) *dto.PayoutResponse {
	return &dto.PayoutResponse{
		ID: o.ID,

		AmountMinor:   o.AmountMinor,
		Currency:      o.Currency,
		Status:        o.Status,
		FailureReason: o.FailureReason,
		CreatedAt:     o.CreatedAt,
		CompletedAt:   o.CompletedAt,
	}
}
