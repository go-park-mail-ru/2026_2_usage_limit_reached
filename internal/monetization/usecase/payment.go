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
	StartPayment(ctx context.Context, orderID uuid.UUID) (*models.PaymentOrder, bool, error)
	CompleteSuccessfulPayment(ctx context.Context, payment dto.PaymentToComplete) (bool, error)
	RecordPendingPayment(ctx context.Context, orderID uuid.UUID, providerPaymentID, providerStatus string) error
	FailPayment(ctx context.Context, orderID uuid.UUID, providerStatus, reason string) error
	GetProcessingOrders(ctx context.Context, limit int) ([]dto.PaymentOrderToReconcile, error)
	CancelExpiredOrders(ctx context.Context, limit int, processingTimeout time.Duration) (int, error)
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

func (uc *MonetizationUsecase) Pay(ctx context.Context, orderID uuid.UUID, savePaymentMethod bool) (string, error) {
	if orderID == uuid.Nil {
		return "", ErrValidation
	}

	currentOrder, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return "", mapRepoError("get payment order before starting payment", err)
	}
	if currentOrder == nil {
		return "", errors.New("get payment order before starting payment: repository returned empty order")
	}
	if currentOrder.Status != models.StatusPending {
		return string(currentOrder.Status), nil
	}
	if currentOrder.Provider != uc.paymentProvider.Name() {
		return "", ErrValidation
	}

	var providerMethodID *string
	if currentOrder.PaymentMethodID != nil {
		method, err := uc.repo.GetPaymentMethodByIDForUser(ctx, currentOrder.PayerID, *currentOrder.PaymentMethodID)
		if err != nil {
			return "", mapRepoError("get payment method before starting payment", err)
		}
		if method == nil {
			return "", errors.New("get payment method before starting payment: repository returned empty method")
		}
		if method.Provider != currentOrder.Provider {
			return "", ErrValidation
		}
		providerMethodID = &method.ProviderMethodID
	}

	order, started, err := uc.paymentRepo.StartPayment(ctx, orderID)
	if err != nil {
		return "", mapRepoError("start payment", err)
	}
	if order == nil {
		return "", errors.New("start payment: repository returned empty order")
	}

	if !started {
		return string(order.Status), nil
	}

	res, err := uc.paymentProvider.Charge(ctx, paymentProvider.ChargeRequest{
		PaymentOrderID:    order.ID,
		AmountMinor:       order.ExpectedAmountMinor,
		Currency:          order.Currency,
		ProviderMethodID:  providerMethodID,
		SavePaymentMethod: savePaymentMethod,
	})
	if err != nil {
		return string(order.Status), fmt.Errorf("charge: %w", err)
	}

	if err := uc.applyChargeResult(ctx, orderID, res); err != nil {
		return "", err
	}

	final, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return "", mapRepoError("get final order", err)
	}
	if final == nil {
		return "", errors.New("get final order: repository returned empty order")
	}

	return string(final.Status), nil
}

func (uc *MonetizationUsecase) ReconcileProcessingOrders(ctx context.Context, limit int) (int, error) {
	orders, err := uc.paymentRepo.GetProcessingOrders(ctx, limit)
	if err != nil {
		return 0, mapRepoError("get processing orders", err)
	}

	reconciled := 0
	var reconcileErrors []error

	for _, order := range orders {
		if order.Provider != uc.paymentProvider.Name() {
			reconcileErrors = append(reconcileErrors, fmt.Errorf(
				"reconcile order %s: unsupported provider %q",
				order.OrderID,
				order.Provider,
			))
			continue
		}

		res, err := uc.paymentProvider.GetPaymentStatus(ctx, order.ProviderPaymentID)
		if err != nil {
			reconcileErrors = append(
				reconcileErrors,
				fmt.Errorf("get payment status for order %s: %w", order.OrderID, err),
			)
			continue
		}

		if res.Status == paymentProvider.ChargePending {
			continue
		}

		if err := uc.applyChargeResult(ctx, order.OrderID, res); err != nil {
			reconcileErrors = append(
				reconcileErrors,
				fmt.Errorf("reconcile order %s: %w", order.OrderID, err),
			)
			continue
		}

		reconciled++
	}

	return reconciled, errors.Join(reconcileErrors...)
}

func (uc *MonetizationUsecase) CancelExpiredOrders(ctx context.Context, limit int, processingTimeout time.Duration) (int, error) {
	count, err := uc.paymentRepo.CancelExpiredOrders(ctx, limit, processingTimeout)
	if err != nil {
		return 0, mapRepoError("cancel expired orders", err)
	}

	return count, nil
}

func (uc *MonetizationUsecase) applyChargeResult(ctx context.Context, orderID uuid.UUID, res paymentProvider.ChargeResult) error {
	switch res.Status {
	case paymentProvider.ChargePending:
		if err := uc.paymentRepo.RecordPendingPayment(ctx, orderID, res.ExternalID, string(res.Status)); err != nil {
			return mapRepoError("record pending payment", err)
		}
		return nil

	case paymentProvider.ChargeSucceeded:
		var paymentMethod *dto.PaymentMethodInfo
		if res.PaymentMethod != nil {
			paymentMethod = &dto.PaymentMethodInfo{
				Saved:            res.PaymentMethod.Saved,
				ProviderMethodID: res.PaymentMethod.ID,
				MethodType:       res.PaymentMethod.Type,
				Title:            res.PaymentMethod.Title,
				CardFirst6:       res.PaymentMethod.CardFirst6,
				CardLast4:        res.PaymentMethod.CardLast4,
				CardType:         res.PaymentMethod.CardType,
				CardExpiryMonth:  res.PaymentMethod.CardExpiryMonth,
				CardExpiryYear:   res.PaymentMethod.CardExpiryYear,
			}
		}
		_, err := uc.paymentRepo.CompleteSuccessfulPayment(ctx, dto.PaymentToComplete{
			OrderID:            orderID,
			ProviderPaymentID:  res.ExternalID,
			ChargedAmountMinor: res.AmountMinor,
			ChargedCurrency:    res.Currency,
			ProviderStatus:     string(res.Status),
			CompletedAt:        res.CompletedAt,
			PaymentMethod:      paymentMethod,
		})
		if err != nil {
			return mapRepoError("complete payment", err)
		}

	case paymentProvider.ChargeFailed, paymentProvider.ChargeNotFound:
		reason := strings.TrimSpace(res.FailureReason)
		if reason == "" {
			if res.Status == paymentProvider.ChargeNotFound {
				reason = "payment not found by provider"
			} else {
				reason = "payment rejected by provider"
			}
		}

		if err := uc.paymentRepo.FailPayment(ctx, orderID, string(res.Status), reason); err != nil {
			return mapRepoError("fail payment", err)
		}

	default:
		return fmt.Errorf("unknown provider charge status %q", res.Status)
	}

	return nil
}
