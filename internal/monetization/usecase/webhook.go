package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
)

func (uc *MonetizationUsecase) HandleYooKassaWebhook(ctx context.Context, eventKind, paymentID string) error {
	if uc.paymentProvider.Name() != "yookassa" {
		return ErrValidation
	}

	result, err := uc.paymentProvider.GetPaymentStatus(ctx, paymentID)
	if err != nil {
		return fmt.Errorf("verify webhook payment: %w", err)
	}
	if result.ExternalID != paymentID {
		return ErrValidation
	}

	expectedStatus := strings.TrimPrefix(eventKind, "payment.")
	if result.ProviderStatus != expectedStatus {
		return ErrConflict
	}
	switch result.ProviderStatus {
	case paymentprovider.StatusSucceeded:
		if result.Status != paymentprovider.ChargeSucceeded || result.CompletedAt.IsZero() {
			return ErrValidation
		}
	case paymentprovider.StatusCanceled:
		if result.Status != paymentprovider.ChargeCanceled {
			return ErrValidation
		}
	default:
		return ErrConflict
	}

	order, err := uc.paymentRepo.GetOrderByID(ctx, result.PaymentOrderID)
	if err != nil {
		return mapRepoError("get webhook payment order", err)
	}
	if order == nil {
		return errors.New("get webhook payment order: repository returned empty order")
	}
	if order.Provider != "yookassa" {
		return ErrValidation
	}
	if order.ProviderPaymentID != nil && *order.ProviderPaymentID != paymentID {
		return ErrConflict
	}

	verified := dto.VerifiedPaymentWebhook{
		Provider:      "yookassa",
		EventKind:     eventKind,
		Payment:       paymentToComplete(result.PaymentOrderID, result, result.ProviderStatus),
		FailureReason: result.FailureReason,
	}
	if result.ConfirmationURL != "" {
		verified.ConfirmationURL = &result.ConfirmationURL
	}
	if result.Status == paymentprovider.ChargeSucceeded && order.Purpose == models.PurposeSubscriptionPeriod {
		authorID, err := uc.repo.GetSubscriptionAuthorByPayment(ctx, order.ID)
		if err != nil {
			return mapRepoError("get webhook subscription author", err)
		}
		if err := uc.checkActiveAuthor(ctx, authorID, "complete webhook subscription"); err != nil {
			if !errors.Is(err, ErrNotFound) {
				return err
			}
			verified.SubscriptionAuthorUnavailable = true
		}
	}

	if err := uc.paymentRepo.ApplyPaymentWebhook(ctx, verified); err != nil {
		return mapRepoError("apply payment webhook", err)
	}
	return nil
}
