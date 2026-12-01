package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentProvider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

type PaymentRepository interface {
	GetOrdersByIDs(ctx context.Context, orderIDs []uuid.UUID) (map[uuid.UUID]*models.PaymentOrder, error)
	GetOrderByID(ctx context.Context, id uuid.UUID) (*models.PaymentOrder, error)
	StartAttempt(ctx context.Context, orderID uuid.UUID) (*models.PaymentOrder, *models.PaymentAttempt, bool, error)
	CompleteSuccessfulAttempt(ctx context.Context, attempt dto.AttemptToComplete) (bool, error)
	FailAttempt(ctx context.Context, orderID, attemptID uuid.UUID, reason string) error
	GetProcessingAttempts(ctx context.Context, limit int) ([]dto.AttemptToReconcile, error)
	CancelExpiredOrders(ctx context.Context, limit int, processingAttemptTimeout time.Duration) (int, error)
	RefundPaidOrder(ctx context.Context, orderID uuid.UUID, reason string) error
}

func (uc *MonetizationUsecase) GetPayments(ctx context.Context, orderIDs []uuid.UUID) (map[uuid.UUID]*models.PaymentOrder, error) {
	if len(orderIDs) == 0 {
		return map[uuid.UUID]*models.PaymentOrder{}, nil
	}

	payments, err := uc.paymentRepo.GetOrdersByIDs(ctx, orderIDs)
	if err != nil {
		return nil, mapRepoError("get payments", err)
	}

	for id, order := range payments {
		if order == nil {
			return nil, fmt.Errorf("get payments: repository returned an empty order for %s", id)
		}
	}

	return payments, nil
}

func (uc *MonetizationUsecase) Pay(ctx context.Context, orderID uuid.UUID) (string, error) {
	if orderID == uuid.Nil {
		return "", ErrValidation
	}

	order, attempt, started, err := uc.paymentRepo.StartAttempt(ctx, orderID)
	if err != nil {
		return "", mapRepoError("start payment attempt", err)
	}
	if order == nil || attempt == nil {
		return "", errors.New("start payment attempt: repository returned empty payment state")
	}

	if attempt.PaymentOrderID != orderID {
		return "", ErrValidation
	}

	// Заказ уже обрабатывается или находится в конечном состоянии.
	if !started {
		return string(order.Status), nil
	}

	res, err := uc.paymentProvider.Charge(ctx, paymentProvider.ChargeRequest{
		AttemptID:   attempt.ID,
		AmountMinor: order.ExpectedAmountMinor,
		Currency:    order.Currency,
	})
	if err != nil {
		return string(order.Status), fmt.Errorf("charge: %w", err)
	}

	if err := uc.applyChargeResult(ctx, orderID, attempt.ID, res); err != nil {
		return "", err
	}

	final, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return "", mapRepoError("get final order", err)
	}

	return string(final.Status), nil
}

func (uc *MonetizationUsecase) ReconcileProcessingAttempts(ctx context.Context, limit int) (int, error) {
	attempts, err := uc.paymentRepo.GetProcessingAttempts(ctx, limit)
	if err != nil {
		return 0, mapRepoError("get processing attempts", err)
	}

	reconciled := 0
	var reconcileErrors []error

	for _, attempt := range attempts {
		res, err := uc.paymentProvider.GetPaymentStatus(ctx, attempt.ID)
		if err != nil {
			reconcileErrors = append(
				reconcileErrors,
				fmt.Errorf("get payment status for attempt %s: %w", attempt.ID, err),
			)
			continue
		}

		if res.Status == paymentProvider.ChargePending {
			continue
		}

		if err := uc.applyChargeResult(ctx, attempt.OrderID, attempt.ID, res); err != nil {
			reconcileErrors = append(
				reconcileErrors,
				fmt.Errorf("reconcile attempt %s: %w", attempt.ID, err),
			)
			continue
		}

		reconciled++
	}

	return reconciled, errors.Join(reconcileErrors...)
}

func (uc *MonetizationUsecase) CancelExpiredOrders(ctx context.Context, limit int, processingAttemptTimeout time.Duration) (int, error) {
	count, err := uc.paymentRepo.CancelExpiredOrders(ctx, limit, processingAttemptTimeout)
	if err != nil {
		return 0, mapRepoError("cancel expired orders", err)
	}

	return count, nil
}

func (uc *MonetizationUsecase) applyChargeResult(ctx context.Context, orderID uuid.UUID, attemptID uuid.UUID, res paymentProvider.ChargeResult) error {
	switch res.Status {
	case paymentProvider.ChargePending:
		// Провайдер ещё не определил окончательный результат
		return nil

	case paymentProvider.ChargeSucceeded:
		_, err := uc.paymentRepo.CompleteSuccessfulAttempt(ctx, dto.AttemptToComplete{
			ID:                    attemptID,
			OrderID:               orderID,
			ExternalTransactionID: res.ExternalID,
			ChargedAmountMinor:    res.AmountMinor,
			ChargedCurrency:       res.Currency,
			CompletedAt:           time.Now(),
		})
		if err != nil {
			return mapRepoError("complete attempt", err)
		}

	case paymentProvider.ChargeFailed, paymentProvider.ChargeNotFound:
		reason := strings.TrimSpace(res.FailureReason)
		if reason == "" {
			if res.Status == paymentProvider.ChargeNotFound {
				reason = "payment attempt not found by provider"
			} else {
				reason = "payment rejected by provider"
			}
		}

		if err := uc.paymentRepo.FailAttempt(ctx, orderID, attemptID, reason); err != nil {
			return mapRepoError("fail attempt", err)
		}

	default:
		return fmt.Errorf("unknown provider charge status %q", res.Status)
	}

	return nil
}
