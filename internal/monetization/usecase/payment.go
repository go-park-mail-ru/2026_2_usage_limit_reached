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
	ClaimRefunds(ctx context.Context, provider string, limit int) ([]*models.Refund, error)
	UpdateRefund(ctx context.Context, update dto.RefundUpdate) error
	ApplyPaymentWebhook(ctx context.Context, event dto.VerifiedPaymentWebhook) error
	GetOrdersByIDs(ctx context.Context, orderIDs []uuid.UUID) (map[uuid.UUID]*models.PaymentOrder, error)
	GetOrderByID(ctx context.Context, id uuid.UUID) (*models.PaymentOrder, error)
	StartPayment(ctx context.Context, orderID uuid.UUID) (*models.PaymentOrder, bool, error)
	CompleteSuccessfulPayment(ctx context.Context, payment dto.PaymentToComplete) (bool, error)
	RecordPendingPayment(ctx context.Context, orderID uuid.UUID, providerPaymentID, providerStatus string, confirmationURL *string) error
	FailPayment(ctx context.Context, orderID uuid.UUID, providerStatus, reason string) error
	GetProcessingOrders(ctx context.Context, limit int) ([]dto.PaymentOrderToReconcile, error)
	CancelExpiredOrders(ctx context.Context, limit int) (int, error)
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

func (uc *MonetizationUsecase) GetPayment(ctx context.Context, payerID, orderID uuid.UUID) (*dto.PaymentResult, error) {
	if payerID == uuid.Nil || orderID == uuid.Nil {
		return nil, ErrValidation
	}

	order, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return nil, mapRepoError("get payment order for user", err)
	}
	if order == nil {
		return nil, errors.New("get payment order for user: repository returned empty order")
	}
	if order.PayerID != payerID {
		return nil, ErrNotFound
	}

	return paymentResultFromOrder(order), nil
}

const providerIdempotencyRetention = 24 * time.Hour

func (uc *MonetizationUsecase) Pay(ctx context.Context, orderID uuid.UUID) (*dto.PaymentResult, error) {
	if orderID == uuid.Nil {
		return nil, ErrValidation
	}

	currentOrder, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return nil, mapRepoError("get payment order before starting payment", err)
	}
	if currentOrder == nil {
		return nil, errors.New("get payment order before starting payment: repository returned empty order")
	}
	if isPaymentInitiationClosed(currentOrder.Status) {
		return paymentResultFromOrder(currentOrder), nil
	}
	if currentOrder.Provider != uc.paymentProvider.Name() {
		return nil, ErrValidation
	}

	if currentOrder.Status == models.StatusProcessing && currentOrder.ProviderPaymentID != nil {
		if currentOrder.ConfirmationURL != nil && *currentOrder.ConfirmationURL != "" {
			return paymentResultFromOrder(currentOrder), nil
		}

		res, err := uc.paymentProvider.GetPaymentStatus(ctx, *currentOrder.ProviderPaymentID)
		if err != nil {
			return paymentResultFromOrder(currentOrder), fmt.Errorf("get payment status before retry: %w", err)
		}
		if err := validatePaymentIdentity(currentOrder, res); err != nil {
			return paymentResultFromOrder(currentOrder), err
		}
		if err := uc.applyChargeResult(ctx, orderID, res); err != nil {
			return uc.resultAfterChargeConflict(ctx, orderID, res, err)
		}
		return uc.getPaymentResult(ctx, orderID)
	}

	if currentOrder.Status == models.StatusProcessing &&
		time.Since(currentOrder.CreatedAt) >= providerIdempotencyRetention {
		return paymentResultFromOrder(currentOrder), errors.New("payment creation idempotency window expired: reconciliation required")
	}
	if currentOrder.Status != models.StatusPending && currentOrder.Status != models.StatusProcessing {
		return paymentResultFromOrder(currentOrder), nil
	}

	if currentOrder.Origin == models.OriginAutoRenewal && currentOrder.PaymentMethodID == nil {
		return nil, ErrValidation
	}

	var providerMethodID *string
	if currentOrder.PaymentMethodID != nil {
		method, err := uc.repo.GetPaymentMethodByIDForUser(ctx, currentOrder.PayerID, *currentOrder.PaymentMethodID)
		if err != nil {
			return nil, mapRepoError("get payment method before starting payment", err)
		}
		if method == nil {
			return nil, errors.New("get payment method before starting payment: repository returned empty method")
		}
		if method.UserID != currentOrder.PayerID {
			return nil, ErrNotFound
		}
		if method.DisabledAt != nil || strings.TrimSpace(method.ProviderMethodID) == "" {
			return nil, ErrValidation
		}
		if method.Provider != currentOrder.Provider {
			return nil, ErrValidation
		}
		providerMethodID = &method.ProviderMethodID
	}

	order, started, err := uc.paymentRepo.StartPayment(ctx, orderID)
	if err != nil {
		return nil, mapRepoError("start payment", err)
	}
	if order == nil {
		return nil, errors.New("start payment: repository returned empty order")
	}

	if !started {
		if order.Status == models.StatusProcessing && order.ProviderPaymentID != nil {
			return uc.Pay(ctx, orderID) // защита от конкурентной оплаты
		}
		return paymentResultFromOrder(order), nil
	}

	res, err := uc.paymentProvider.Charge(ctx, paymentProvider.ChargeRequest{
		PaymentOrderID:    order.ID,
		AmountMinor:       order.ExpectedAmountMinor,
		Currency:          order.Currency,
		ProviderMethodID:  providerMethodID,
		SavePaymentMethod: order.SavePaymentMethod,
	})
	if err != nil {
		return paymentResultFromOrder(order), fmt.Errorf("charge: %w", err)
	}

	if err := validatePaymentIdentity(order, res); err != nil {
		return paymentResultFromOrder(order), err
	}
	if err := uc.applyChargeResult(ctx, orderID, res); err != nil {
		return uc.resultAfterChargeConflict(ctx, orderID, res, err)
	}

	return uc.getPaymentResult(ctx, orderID)
}

func (uc *MonetizationUsecase) resultAfterChargeConflict(ctx context.Context, orderID uuid.UUID, res *paymentProvider.ChargeResult, chargeErr error) (*dto.PaymentResult, error) {
	latest, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return nil, errors.Join(chargeErr, mapRepoError("get order after payment result conflict", err))
	}
	if latest == nil {
		return nil, errors.Join(chargeErr, errors.New("get order after payment result conflict: repository returned empty order"))
	}

	if errors.Is(chargeErr, ErrConflict) &&
		res.Status == paymentProvider.ChargePending &&
		latest.Status == models.StatusPaid &&
		latest.ProviderStatus == models.ProviderStatusSucceeded &&
		latest.ProviderPaymentID != nil && *latest.ProviderPaymentID == res.ExternalID { // запрещаем перезапись успешного результата
		return paymentResultFromOrder(latest), nil
	}
	return paymentResultFromOrder(latest), chargeErr
}

func (uc *MonetizationUsecase) getPaymentResult(ctx context.Context, orderID uuid.UUID) (*dto.PaymentResult, error) {
	final, err := uc.paymentRepo.GetOrderByID(ctx, orderID)
	if err != nil {
		return nil, mapRepoError("get final order", err)
	}
	if final == nil {
		return nil, errors.New("get final order: repository returned empty order")
	}

	return paymentResultFromOrder(final), nil
}

func paymentResultFromOrder(order *models.PaymentOrder) *dto.PaymentResult {
	confirmationURL := order.ConfirmationURL
	if isPaymentInitiationClosed(order.Status) {
		confirmationURL = nil
	}
	return &dto.PaymentResult{
		PaymentOrderID:  order.ID,
		Status:          string(order.Status),
		ConfirmationURL: confirmationURL,
	}
}

func isPaymentInitiationClosed(status models.PaymentOrderStatus) bool {
	return status == models.StatusPaid ||
		status == models.StatusCanceled ||
		status == models.StatusFailed
}

func (uc *MonetizationUsecase) ReconcileProcessingOrders(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, ErrValidation
	}

	orders, err := uc.paymentRepo.GetProcessingOrders(ctx, limit)
	if err != nil {
		return 0, mapRepoError("get processing orders", err)
	}

	reconciled := 0
	var failures []error
	for _, item := range orders {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		completed, err := uc.reconcilePayment(ctx, item, limit)
		if err != nil {
			failures = append(failures, fmt.Errorf("reconcile order %s: %w", item.OrderID, err))
			continue
		}
		if completed {
			reconciled++
		}
	}
	return reconciled, errors.Join(failures...)
}

func (uc *MonetizationUsecase) reconcilePayment(ctx context.Context, item dto.PaymentOrderToReconcile, limit int) (bool, error) {
	if item.Provider != uc.paymentProvider.Name() {
		return false, ErrValidation
	}

	order, err := uc.paymentRepo.GetOrderByID(ctx, item.OrderID)
	if err != nil {
		return false, mapRepoError("get order for reconciliation", err)
	}
	if order == nil {
		return false, errors.New("reconcile: repository returned empty order")
	}
	if order.Provider != item.Provider {
		return false, ErrValidation
	}
	if order.Status != models.StatusProcessing && !(order.Status == models.StatusPaid && order.Purpose == models.PurposeSubscriptionPeriod) {
		return false, nil
	}

	result, err := uc.getPaymentForReconciliation(ctx, order, limit)
	if errors.Is(err, paymentProvider.ErrSearchInProgress) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get provider payment for reconciliation: %w", err)
	}

	if order.Provider == "yookassa" {
		if err := validatePaymentIdentity(order, result); err != nil {
			return false, err
		}
		if result.Status == paymentProvider.ChargePending {
			if result.ProviderStatus == paymentProvider.StatusSucceeded ||
				result.ProviderStatus == paymentProvider.StatusCanceled ||
				result.ProviderStatus == "" ||
				result.AmountMinor != order.ExpectedAmountMinor ||
				result.Currency != order.Currency {
				return false, ErrValidation
			}
			err := uc.applyChargeResult(ctx, order.ID, result)
			if err != nil {
				_, err = uc.resultAfterChargeConflict(ctx, order.ID, result, err)
			}
			return false, err
		}

		if err := validateYooKassaPayment(*result); err != nil {
			return false, err
		}
		if err := uc.applyVerifiedYooKassaPayment(ctx, result); err != nil {
			return false, err
		}
		return true, nil
	}
	if result.Status == paymentProvider.ChargePending {
		return false, nil
	}
	if order.Purpose == models.PurposeSubscriptionPeriod &&
		(result.Status == paymentProvider.ChargeSucceeded || result.Status == paymentProvider.ChargeCanceled) {
		verified := *result
		if verified.ProviderStatus == "" {
			verified.ProviderStatus = string(verified.Status)
		}
		if err := uc.applyVerifiedPayment(ctx, order, &verified); err != nil {
			return false, err
		}
		return true, nil
	}
	if err := uc.applyChargeResult(ctx, order.ID, result); err != nil {
		return false, err
	}
	if order.Purpose == models.PurposeSubscriptionPeriod {
		if err := uc.repo.FailSubscriptionPurchase(ctx, order.ID); err != nil {
			return false, mapRepoError("fail reconciled subscription purchase", err)
		}
	}
	return true, nil
}

func (uc *MonetizationUsecase) getPaymentForReconciliation(ctx context.Context, order *models.PaymentOrder, limit int) (*paymentProvider.ChargeResult, error) {
	if order.ProviderPaymentID != nil {
		res, err := uc.paymentProvider.GetPaymentStatus(ctx, *order.ProviderPaymentID)
		return res, err
	}
	if time.Since(order.CreatedAt) >= providerIdempotencyRetention {
		finder, ok := uc.paymentProvider.(paymentProvider.PaymentFinder)
		if !ok {
			return nil, errors.New("provider does not support payment search after idempotency expiration")
		}
		res, err := finder.FindPayment(ctx, order.ID, order.CreatedAt, limit) // Если прошло 24 часа от создания локального заказа, повторного POST нет, выполняем поиск по API провайдера
		return res, err
	}

	if _, err := uc.Pay(ctx, order.ID); err != nil {
		return nil, err
	}

	latest, err := uc.paymentRepo.GetOrderByID(ctx, order.ID)
	if err != nil {
		return nil, mapRepoError("get recovered order", err)
	}
	if latest == nil || latest.ProviderPaymentID == nil {
		return nil, errors.New("payment ID remains unknown")
	}

	return uc.paymentProvider.GetPaymentStatus(ctx, *latest.ProviderPaymentID)
}

func (uc *MonetizationUsecase) CancelExpiredOrders(ctx context.Context, limit int) (int, error) {
	count, err := uc.paymentRepo.CancelExpiredOrders(ctx, limit)
	if err != nil {
		return 0, mapRepoError("cancel expired orders", err)
	}

	return count, nil
}

func (uc *MonetizationUsecase) applyChargeResult(ctx context.Context, orderID uuid.UUID, res *paymentProvider.ChargeResult) error {
	providerStatus := res.ProviderStatus
	if providerStatus == "" {
		providerStatus = string(res.Status)
	}

	switch res.Status {
	case paymentProvider.ChargePending:
		var confirmationURL *string
		if res.ConfirmationURL != "" {
			confirmationURL = &res.ConfirmationURL
		}
		if err := uc.paymentRepo.RecordPendingPayment(ctx, orderID, res.ExternalID, providerStatus, confirmationURL); err != nil {
			return mapRepoError("record pending payment", err)
		}
		return nil

	case paymentProvider.ChargeSucceeded:
		_, err := uc.paymentRepo.CompleteSuccessfulPayment(ctx, paymentToComplete(orderID, *res, providerStatus))
		if err != nil {
			return mapRepoError("complete payment", err)
		}

	case paymentProvider.ChargeCanceled, paymentProvider.ChargeNotFound:
		if res.ExternalID != "" {
			if err := uc.paymentRepo.RecordPendingPayment(ctx, orderID, res.ExternalID, providerStatus, nil); err != nil {
				return mapRepoError("record rejected payment", err)
			}
		}
		reason := strings.TrimSpace(res.FailureReason)
		if reason == "" {
			if res.Status == paymentProvider.ChargeNotFound {
				reason = "payment not found by provider"
			} else {
				reason = "payment rejected by provider"
			}
		}

		if err := uc.paymentRepo.FailPayment(ctx, orderID, providerStatus, reason); err != nil {
			return mapRepoError("fail payment", err)
		}

	default:
		return fmt.Errorf("unknown provider charge status %q", res.Status)
	}

	return nil
}

func paymentToComplete(orderID uuid.UUID, res paymentProvider.ChargeResult, providerStatus string) dto.PaymentToComplete {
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
	return dto.PaymentToComplete{
		OrderID:            orderID,
		ProviderPaymentID:  res.ExternalID,
		ChargedAmountMinor: res.AmountMinor,
		ChargedCurrency:    res.Currency,
		ProviderStatus:     providerStatus,
		CompletedAt:        res.CompletedAt,
		PaymentMethod:      paymentMethod,
	}
}

func validatePaymentIdentity(order *models.PaymentOrder, result *paymentProvider.ChargeResult) error {
	if result == nil {
		return errors.New("empty provider payment")
	}
	if order.Provider == "yookassa" {
		if result.Status == paymentProvider.ChargeNotFound {
			return errors.New("provider payment not found; outcome remains unknown")
		}
		if result.ExternalID == "" || result.PaymentOrderID != order.ID || (order.ProviderPaymentID != nil && *order.ProviderPaymentID != result.ExternalID) {
			return ErrConflict
		}
	}
	return nil
}
