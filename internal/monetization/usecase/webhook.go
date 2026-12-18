package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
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
	if err := validateYooKassaPayment(*result); err != nil {
		return err
	}
	return uc.applyVerifiedYooKassaPayment(ctx, result)
}

func validateYooKassaPayment(result paymentprovider.ChargeResult) error {
	if result.ExternalID == "" || result.PaymentOrderID == uuid.Nil || result.AmountMinor <= 0 || result.Currency != "RUB" {
		return ErrValidation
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

	return nil
}

func (uc *MonetizationUsecase) applyVerifiedYooKassaPayment(ctx context.Context, result *paymentprovider.ChargeResult) error {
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
	if order.ProviderPaymentID != nil && *order.ProviderPaymentID != result.ExternalID {
		return ErrConflict
	}

	return uc.applyVerifiedPayment(ctx, order, result)
}

func (uc *MonetizationUsecase) applyVerifiedPayment(ctx context.Context, order *models.PaymentOrder, result *paymentprovider.ChargeResult) error {
	eventKind := paymentprovider.WebhookPaymentSucceeded
	if result.Status == paymentprovider.ChargeCanceled {
		eventKind = paymentprovider.WebhookPaymentCanceled
	}

	verified := dto.VerifiedPaymentWebhook{
		Provider:      order.Provider,
		EventKind:     eventKind,
		Payment:       paymentToComplete(order.ID, *result, result.ProviderStatus),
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
