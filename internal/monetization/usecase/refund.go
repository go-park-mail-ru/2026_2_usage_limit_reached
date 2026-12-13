package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

func (uc *MonetizationUsecase) ProcessRefunds(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, ErrValidation
	}
	provider, ok := uc.paymentProvider.(paymentprovider.RefundProvider)
	if !ok {
		return 0, errors.New("active provider does not support refunds")
	}
	providerName := uc.paymentProvider.Name()
	refunds, err := uc.paymentRepo.ClaimRefunds(ctx, providerName, limit)
	if err != nil {
		return 0, mapRepoError("claim refunds", err)
	}
	completed := 0
	var failures []error
	for _, refund := range refunds {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		if refund == nil || refund.Provider != providerName {
			failures = append(failures, ErrValidation)
			continue
		}
		done, err := uc.processRefund(ctx, provider, refund, limit)
		if err != nil {
			failures = append(failures, fmt.Errorf("process refund %s: %w", refund.ID, err))
			continue
		}
		if done {
			completed++
		}
	}
	return completed, errors.Join(failures...)
}

func (uc *MonetizationUsecase) processRefund(ctx context.Context, provider paymentprovider.RefundProvider, refund *models.Refund, limit int) (bool, error) {
	if refund == nil || refund.ID == uuid.Nil || refund.AmountMinor <= 0 || refund.Currency != "RUB" || refund.ProviderPaymentID == "" || refund.ProcessingStartedAt == nil {
		return false, ErrValidation
	}

	req := paymentprovider.RefundRequest{
		RefundID:          refund.ID,
		ProviderPaymentID: refund.ProviderPaymentID,
		AmountMinor:       refund.AmountMinor,
		Currency:          refund.Currency,
		Reason:            refund.Reason,
	}
	var (
		result *paymentprovider.RefundResult
		err    error
	)

	if refund.ExternalRefundID != nil {
		result, err = provider.GetRefundStatus(ctx, *refund.ExternalRefundID)
	} else if time.Since(*refund.ProcessingStartedAt) >= providerIdempotencyRetention {
		result, err = provider.FindRefund(ctx, req, *refund.ProcessingStartedAt, limit)
	} else {
		result, err = provider.CreateRefund(ctx, req)
		if err != nil {
			return false, err
		}
		if err := validateRefundResult(refund, result); err != nil {
			return false, err
		}
		if err := uc.paymentRepo.UpdateRefund(ctx, refundUpdate(refund, result, false)); err != nil {
			return false, mapRepoError("record created refund", err)
		}
		expected := *refund
		expected.ExternalRefundID = &result.ExternalID
		refund = &expected
		result, err = provider.GetRefundStatus(ctx, result.ExternalID)
	}
	if errors.Is(err, paymentprovider.ErrSearchInProgress) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := validateRefundResult(refund, result); err != nil {
		return false, err
	}
	if err := uc.paymentRepo.UpdateRefund(ctx, refundUpdate(refund, result, true)); err != nil {
		return false, mapRepoError("apply confirmed refund", err)
	}
	return result.ProviderStatus == paymentprovider.StatusSucceeded || result.ProviderStatus == paymentprovider.StatusCanceled, nil
}

func validateRefundResult(refund *models.Refund, result *paymentprovider.RefundResult) error {
	if result == nil {
		return errors.New("refund provider returned empty result")
	}
	if result.ProviderStatus == paymentprovider.StatusNotFound {
		return errors.New("refund outcome remains unknown")
	}
	if result.ExternalID == "" || result.ProviderStatus == "" || result.ProviderPaymentID != refund.ProviderPaymentID || result.AmountMinor != refund.AmountMinor || result.Currency != refund.Currency {
		return ErrValidation
	}
	if refund.ExternalRefundID != nil && *refund.ExternalRefundID != result.ExternalID {
		return ErrConflict
	}
	if result.RefundID != uuid.Nil && result.RefundID != refund.ID {
		return ErrConflict
	}
	return nil
}

func refundUpdate(refund *models.Refund, result *paymentprovider.RefundResult, confirmed bool) dto.RefundUpdate {
	return dto.RefundUpdate{
		RefundID:          refund.ID,
		Provider:          refund.Provider,
		ExternalRefundID:  result.ExternalID,
		ProviderPaymentID: result.ProviderPaymentID,
		AmountMinor:       result.AmountMinor,
		Currency:          result.Currency,
		ProviderStatus:    result.ProviderStatus,
		FailureReason:     result.FailureReason,
		Confirmed:         confirmed,
	}
}
