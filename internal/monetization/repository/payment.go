package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	reasonOrderCanceled  = "order_canceled"
	reasonAmountMismatch = "amount_mismatch"
)

func createOrGetPaymentOrder(ctx context.Context, tx pgx.Tx, req dto.CreatePaymentOrder) (*models.PaymentOrder, bool, error) {
	order := &models.PaymentOrder{}
	const query = `
		INSERT INTO payment_order (
			payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
			provider, payment_method_id, save_payment_method, expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $8, $9, $10)
		ON CONFLICT (payer_id, request_key) DO NOTHING
		RETURNING
			id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
			provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
			failure_reason, completed_at, confirmation_url, save_payment_method, payment_method_id, saved_payment_method_id,
			expires_at, paid_at, canceled_at, created_at, updated_at
	`
	err := tx.QueryRow(ctx, query,
		req.PayerID, req.RequestKey, req.Purpose, req.Origin,
		req.ExpectedAmountMinor, req.Currency, req.Provider, req.PaymentMethodID,
		req.SavePaymentMethod, req.ExpiresAt,
	).Scan(
		&order.ID, &order.PayerID, &order.RequestKey, &order.Purpose, &order.Origin,
		&order.ExpectedAmountMinor, &order.Currency, &order.Status, &order.Provider,
		&order.ProviderPaymentID, &order.ProviderStatus, &order.ChargedAmountMinor,
		&order.ChargedCurrency, &order.FailureReason, &order.CompletedAt, &order.ConfirmationURL,
		&order.SavePaymentMethod, &order.PaymentMethodID, &order.SavedPaymentMethodID, &order.ExpiresAt, &order.PaidAt, &order.CanceledAt,
		&order.CreatedAt, &order.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		order, err := getExistingPaymentOrder(ctx, tx, req.PayerID, req.RequestKey)
		if err != nil {
			return nil, false, err
		}
		return order, false, nil
	}
	if err != nil {
		parsedErr := postgres.ParseError(err)
		if errors.Is(parsedErr, postgres.ErrFKViolation) ||
			errors.Is(parsedErr, postgres.ErrCheckViolation) ||
			errors.Is(parsedErr, postgres.ErrUniqViolation) {
			return nil, false, fmt.Errorf("%w: %w", models.ErrPaymentOrderValidation, parsedErr)
		}
		return nil, false, fmt.Errorf("insert payment order: %w", err)
	}
	if err := validatePaymentMethod(ctx, tx, req.PayerID, req.Provider, req.PaymentMethodID); err != nil {
		return nil, false, err
	}
	return order, true, nil
}

func getExistingPaymentOrder(ctx context.Context, tx pgx.Tx, payerID uuid.UUID, requestKey string) (*models.PaymentOrder, error) {
	const query = `
		SELECT
			id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
			provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
			failure_reason, completed_at, confirmation_url, save_payment_method, payment_method_id, saved_payment_method_id,
			expires_at, paid_at, canceled_at, created_at, updated_at
		FROM payment_order
		WHERE payer_id = $1 AND request_key = $2
		FOR UPDATE
	`

	order := &models.PaymentOrder{}
	err := tx.QueryRow(ctx, query, payerID, requestKey).Scan(
		&order.ID, &order.PayerID, &order.RequestKey, &order.Purpose, &order.Origin,
		&order.ExpectedAmountMinor, &order.Currency, &order.Status, &order.Provider,
		&order.ProviderPaymentID, &order.ProviderStatus, &order.ChargedAmountMinor,
		&order.ChargedCurrency, &order.FailureReason, &order.CompletedAt, &order.ConfirmationURL,
		&order.SavePaymentMethod, &order.PaymentMethodID, &order.SavedPaymentMethodID, &order.ExpiresAt, &order.PaidAt, &order.CanceledAt,
		&order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPaymentOrderNotFound
		}
		return nil, fmt.Errorf("get existing payment order: %w", err)
	}
	return order, nil
}

func validatePaymentMethod(ctx context.Context, tx pgx.Tx, payerID uuid.UUID, provider string, paymentMethodID *uuid.UUID) error {
	if paymentMethodID == nil {
		return nil
	}

	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM payment_method
			WHERE id = $1
				AND user_id = $2
				AND provider = $3
				AND disabled_at IS NULL
		)
	`
	var usable bool
	if err := tx.QueryRow(ctx, query, *paymentMethodID, payerID, provider).Scan(&usable); err != nil {
		return fmt.Errorf("validate payment method: %w", err)
	}
	if !usable {
		return models.ErrPaymentOrderValidation
	}

	return nil
}

func validateSubscriptionRenewal(ctx context.Context, tx pgx.Tx, order *models.PaymentOrder) error {
	if order.Origin != models.OriginAutoRenewal {
		return nil
	}
	if order.PaymentMethodID == nil {
		return models.ErrPaymentOrderValidation
	}
	const query = `
        SELECT EXISTS (
            SELECT 1 FROM subscription s
            JOIN subscription_period sp ON sp.subscription_id = s.id
            JOIN billing_plan bp ON bp.id = sp.billing_plan_id
            JOIN subscription_type st ON st.id = bp.subscription_type_id
            WHERE sp.payment_order_id = $1 AND s.user_id = $2
                AND s.status = 'active' AND s.cancellation_requested_at IS NULL
                AND st.retired_at IS NULL
        )
    `
	var active bool
	if err := tx.QueryRow(ctx, query, order.ID, order.PayerID).Scan(&active); err != nil {
		return fmt.Errorf("validate subscription renewal: %w", err)
	}
	if !active {
		return models.ErrSubscriptionChanged
	}
	return nil
}

func (r *MonetizationRepository) StartPayment(ctx context.Context, orderID uuid.UUID) (*models.PaymentOrder, bool, error) {
	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "start payment"),
		slog.String("order_id", orderID.String()),
	)

	order := &models.PaymentOrder{}
	started := false

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const lockOrder = `
			SELECT
				id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
				provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
				failure_reason, completed_at, confirmation_url, save_payment_method, payment_method_id, saved_payment_method_id,
				expires_at, paid_at, canceled_at, created_at, updated_at
			FROM payment_order
			WHERE id = $1
			FOR UPDATE
		`

		err := tx.QueryRow(ctx, lockOrder, orderID).Scan(
			&order.ID,
			&order.PayerID,
			&order.RequestKey,
			&order.Purpose,
			&order.Origin,
			&order.ExpectedAmountMinor,
			&order.Currency,
			&order.Status,
			&order.Provider,
			&order.ProviderPaymentID,
			&order.ProviderStatus,
			&order.ChargedAmountMinor,
			&order.ChargedCurrency,
			&order.FailureReason,
			&order.CompletedAt,
			&order.ConfirmationURL,
			&order.SavePaymentMethod,
			&order.PaymentMethodID,
			&order.SavedPaymentMethodID,
			&order.ExpiresAt,
			&order.PaidAt,
			&order.CanceledAt,
			&order.CreatedAt,
			&order.UpdatedAt,
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return fmt.Errorf("lock payment order: %w", err)
		}

		if order.Status == models.StatusProcessing && order.ProviderPaymentID == nil {
			if err := validatePaymentMethod(ctx, tx, order.PayerID, order.Provider, order.PaymentMethodID); err != nil {
				return err
			}
			if err := validateSubscriptionRenewal(ctx, tx, order); err != nil {
				return err
			}
			started = true
			return nil
		}
		if order.Status != models.StatusPending ||
			order.ProviderStatus != models.ProviderStatusCreated ||
			order.ProviderPaymentID != nil {
			return nil
		}
		if err := validatePaymentMethod(ctx, tx, order.PayerID, order.Provider, order.PaymentMethodID); err != nil {
			return err
		}

		if err := validateSubscriptionRenewal(ctx, tx, order); err != nil {
			return err
		}

		const startOrder = `
			UPDATE payment_order
			SET status = 'processing'
			WHERE id = $1
				AND status = 'pending'
				AND provider_status = 'created'
				AND provider_payment_id IS NULL
				AND (expires_at IS NULL OR expires_at > clock_timestamp())
		`

		result, err := tx.Exec(ctx, startOrder, orderID)
		if err != nil {
			return fmt.Errorf("mark payment order processing: %w", err)
		}

		// Заказ уже истек. Впоследствии его отменит expiration worker.
		if result.RowsAffected() != 1 {
			return nil
		}

		order.Status = models.StatusProcessing
		started = true

		return nil
	})

	if err != nil {
		return nil, false, fmt.Errorf("start payment: %w", err)
	}

	return order, started, nil
}

func (r *MonetizationRepository) GetOrdersByIDs(ctx context.Context, orderIDs []uuid.UUID) (map[uuid.UUID]*models.PaymentOrder, error) {
	orderIDs = uniqueUUIDs(orderIDs)

	if len(orderIDs) == 0 {
		return map[uuid.UUID]*models.PaymentOrder{}, nil
	}

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get orders"),
		slog.Int("count", len(orderIDs)),
	)

	const query = `
		SELECT
			id,
			payer_id,
			request_key,
			purpose,
			origin,
			expected_amount_minor,
			currency,
			status,
			provider,
			provider_payment_id,
			provider_status,
			charged_amount_minor,
			charged_currency,
			failure_reason,
			completed_at,
			confirmation_url,
			save_payment_method,
			payment_method_id,
			saved_payment_method_id,
			expires_at,
			paid_at,
			canceled_at,
			created_at,
			updated_at
		FROM payment_order
		WHERE id = ANY($1::uuid[])
	`

	orders := make(map[uuid.UUID]*models.PaymentOrder, len(orderIDs))

	rows, err := r.pool.Query(ctx, query, orderIDs)
	if err != nil {
		return nil, fmt.Errorf("get payment orders: %w", err)
	}

	for rows.Next() {
		order := &models.PaymentOrder{}

		err := rows.Scan(
			&order.ID,
			&order.PayerID,
			&order.RequestKey,
			&order.Purpose,
			&order.Origin,
			&order.ExpectedAmountMinor,
			&order.Currency,
			&order.Status,
			&order.Provider,
			&order.ProviderPaymentID,
			&order.ProviderStatus,
			&order.ChargedAmountMinor,
			&order.ChargedCurrency,
			&order.FailureReason,
			&order.CompletedAt,
			&order.ConfirmationURL,
			&order.SavePaymentMethod,
			&order.PaymentMethodID,
			&order.SavedPaymentMethodID,
			&order.ExpiresAt,
			&order.PaidAt,
			&order.CanceledAt,
			&order.CreatedAt,
			&order.UpdatedAt,
		)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan payment order: %w", err)
		}

		orders[order.ID] = order
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate payment orders: %w", err)
	}
	rows.Close()

	if len(orders) != len(orderIDs) {
		return nil, models.ErrPaymentOrderNotFound
	}

	return orders, nil
}

func (r *MonetizationRepository) GetOrderByID(ctx context.Context, id uuid.UUID) (*models.PaymentOrder, error) {
	const query = `
		SELECT
			id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
			provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
			failure_reason, completed_at, confirmation_url, save_payment_method, payment_method_id, saved_payment_method_id,
			expires_at, paid_at, canceled_at, created_at, updated_at
		FROM payment_order WHERE id = $1
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get order by ID"),
		slog.String("id", id.String()),
	)

	order := &models.PaymentOrder{}
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&order.ID,
		&order.PayerID,
		&order.RequestKey,
		&order.Purpose,
		&order.Origin,
		&order.ExpectedAmountMinor,
		&order.Currency,
		&order.Status,
		&order.Provider,
		&order.ProviderPaymentID,
		&order.ProviderStatus,
		&order.ChargedAmountMinor,
		&order.ChargedCurrency,
		&order.FailureReason,
		&order.CompletedAt,
		&order.ConfirmationURL,
		&order.SavePaymentMethod,
		&order.PaymentMethodID,
		&order.SavedPaymentMethodID,
		&order.ExpiresAt,
		&order.PaidAt,
		&order.CanceledAt,
		&order.CreatedAt,
		&order.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPaymentOrderNotFound
		}
		return nil, fmt.Errorf("get payment order error: %w", err)
	}

	return order, nil
}

func (r *MonetizationRepository) CompleteSuccessfulPayment(ctx context.Context, payment dto.PaymentToComplete) (bool, error) {
	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "complete successful payment"),
		slog.String("order_id", payment.OrderID.String()),
		slog.String("provider_payment_id", payment.ProviderPaymentID),
	)

	requireRefund := false
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var txErr error
		requireRefund, txErr = r.completeSuccessfulPayment(ctx, tx, payment)
		return txErr
	})
	if err != nil {
		if errors.Is(err, models.ErrPaymentOrderNotFound) ||
			errors.Is(err, models.ErrPaymentOrderValidation) ||
			errors.Is(err, models.ErrPaymentOperationConflict) {
			return false, err
		}

		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrUniqViolation) {
			return false, models.ErrPaymentOperationConflict
		}
		if errors.Is(parsed, postgres.ErrFKViolation) || errors.Is(parsed, postgres.ErrCheckViolation) {
			return false, models.ErrPaymentOrderValidation
		}

		return false, fmt.Errorf("complete successful payment: %w", err)
	}
	return requireRefund, nil
}

func (r *MonetizationRepository) completeSuccessfulPayment(ctx context.Context, tx pgx.Tx, payment dto.PaymentToComplete) (bool, error) {
	requireRefund := false

	const lockOrder = `
		SELECT
			status, purpose, payer_id, provider, expected_amount_minor, currency,
			provider_payment_id, provider_status, charged_amount_minor, charged_currency, completed_at,
			save_payment_method, payment_method_id, saved_payment_method_id
		FROM payment_order
		WHERE id = $1
		FOR UPDATE
	`

	order := models.PaymentOrder{ID: payment.OrderID}
	err := tx.QueryRow(ctx, lockOrder, payment.OrderID).Scan(
		&order.Status,
		&order.Purpose,
		&order.PayerID,
		&order.Provider,
		&order.ExpectedAmountMinor,
		&order.Currency,
		&order.ProviderPaymentID,
		&order.ProviderStatus,
		&order.ChargedAmountMinor,
		&order.ChargedCurrency,
		&order.CompletedAt,
		&order.SavePaymentMethod, &order.PaymentMethodID, &order.SavedPaymentMethodID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return requireRefund, models.ErrPaymentOrderNotFound
		}
		return requireRefund, fmt.Errorf("lock payment order: %w", err)
	}

	if order.ProviderPaymentID != nil && *order.ProviderPaymentID != payment.ProviderPaymentID {
		return requireRefund, models.ErrPaymentOperationConflict
	}

	if order.ProviderStatus == models.ProviderStatusSucceeded {
		sameResult := equalOptionalPtr(order.ProviderPaymentID, &payment.ProviderPaymentID) &&
			equalOptionalPtr(order.ChargedAmountMinor, &payment.ChargedAmountMinor) &&
			equalOptionalPtr(order.ChargedCurrency, &payment.ChargedCurrency) &&
			order.CompletedAt != nil && order.CompletedAt.Equal(payment.CompletedAt)
		if !sameResult {
			return requireRefund, models.ErrPaymentOperationConflict
		}
		switch order.Status {
		case models.StatusCanceled:
			requireRefund = true
			return requireRefund, r.makeRefund(ctx, tx, payment.OrderID, reasonOrderCanceled)
		case models.StatusFailed:
			if order.ExpectedAmountMinor != payment.ChargedAmountMinor || order.Currency != payment.ChargedCurrency {
				requireRefund = true
				return requireRefund, r.makeRefund(ctx, tx, payment.OrderID, reasonAmountMismatch)
			}
			return requireRefund, models.ErrPaymentOperationConflict
		case models.StatusPaid:
			return requireRefund, r.saveOrderPaymentMethod(ctx, tx, order, payment.PaymentMethod)
		default:
			return requireRefund, models.ErrPaymentOperationConflict
		}
	}

	if err := saveSuccessfulPayment(ctx, tx, payment); err != nil {
		return requireRefund, err
	}

	switch order.Status {
	case models.StatusCanceled:
		requireRefund = true
		return requireRefund, r.makeRefund(ctx, tx, payment.OrderID, reasonOrderCanceled)
	case models.StatusPaid:
		return requireRefund, models.ErrPaymentOperationConflict
	case models.StatusPending, models.StatusProcessing, models.StatusFailed:
		// Соответствующий поздний успех может восстановить неудачный заказ
	default:
		return requireRefund, models.ErrPaymentOrderValidation
	}

	if order.ExpectedAmountMinor != payment.ChargedAmountMinor || order.Currency != payment.ChargedCurrency {
		if order.Status == models.StatusPending || order.Status == models.StatusProcessing {
			if err := failOrder(ctx, tx, payment.OrderID); err != nil {
				return requireRefund, err
			}
		}
		requireRefund = true
		return requireRefund, r.makeRefund(ctx, tx, payment.OrderID, reasonAmountMismatch)
	}

	if err := r.saveOrderPaymentMethod(ctx, tx, order, payment.PaymentMethod); err != nil {
		return requireRefund, err
	}
	return requireRefund, markOrderPaid(ctx, tx, payment)
}

func (r *MonetizationRepository) saveOrderPaymentMethod(ctx context.Context, tx pgx.Tx, order models.PaymentOrder, info *dto.PaymentMethodInfo) error {
	if !order.SavePaymentMethod || order.PaymentMethodID != nil || order.SavedPaymentMethodID != nil || info == nil || !info.Saved {
		return nil
	}
	savepoint, err := tx.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin payment method savepoint: %w", err)
	}
	if err := linkOrderPaymentMethod(ctx, savepoint, order, *info); err != nil {
		if rollbackErr := savepoint.Rollback(ctx); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("rollback payment method savepoint: %w", rollbackErr))
		}
		r.logger.WarnContext(ctx, "payment method was not saved",
			slog.String("order_id", order.ID.String()),
			slog.String("error_type", fmt.Sprintf("%T", err)),
			slog.Bool("validation_error", errors.Is(err, models.ErrPaymentMethodValidation)),
			slog.Bool("ownership_conflict", errors.Is(err, models.ErrPaymentMethodConflict)),
		)
		return nil
	}
	if err := savepoint.Commit(ctx); err != nil {
		return fmt.Errorf("release payment method savepoint: %w", err)
	}
	return nil
}

func linkOrderPaymentMethod(ctx context.Context, tx pgx.Tx, order models.PaymentOrder, info dto.PaymentMethodInfo) error {
	if strings.TrimSpace(info.ProviderMethodID) == "" || strings.TrimSpace(info.MethodType) == "" {
		return models.ErrPaymentMethodValidation
	}
	method, err := upsertPaymentMethod(ctx, tx, order.PayerID, order.Provider, info)
	if err != nil {
		return fmt.Errorf("save payment method for order: %w", err)
	}
	const updateOrder = `
        UPDATE payment_order
        SET saved_payment_method_id = $2
        WHERE id = $1 AND saved_payment_method_id IS NULL
    `
	result, err := tx.Exec(ctx, updateOrder, order.ID, method.ID)
	if err != nil {
		return paymentMethodWriteError("link saved payment method to order", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}

func saveSuccessfulPayment(ctx context.Context, tx pgx.Tx, payment dto.PaymentToComplete) error {
	const updatePayment = `
		UPDATE payment_order
		SET provider_payment_id = $2,
			provider_status = $3,
			charged_amount_minor = $4,
			charged_currency = $5,
			failure_reason = NULL,
			completed_at = $6
		WHERE id = $1
			AND provider_status <> 'succeeded'
			AND (provider_payment_id IS NULL OR provider_payment_id = $2)
	`

	result, err := tx.Exec(ctx, updatePayment,
		payment.OrderID,
		payment.ProviderPaymentID,
		payment.ProviderStatus,
		payment.ChargedAmountMinor,
		payment.ChargedCurrency,
		payment.CompletedAt,
	)
	if err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrUniqViolation) {
			return models.ErrPaymentOperationConflict
		}
		if errors.Is(parsed, postgres.ErrFKViolation) || errors.Is(parsed, postgres.ErrCheckViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("save successful payment: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}

func markOrderPaid(ctx context.Context, tx pgx.Tx, payment dto.PaymentToComplete) error {
	const markAsPaid = `
		UPDATE payment_order
		SET status = 'paid', paid_at = now()
		WHERE id = $1
			AND status IN ('pending', 'processing', 'failed')
			AND expected_amount_minor = $2
			AND currency = $3
	`

	result, err := tx.Exec(ctx, markAsPaid,
		payment.OrderID,
		payment.ChargedAmountMinor,
		payment.ChargedCurrency,
	)
	if err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrFKViolation) ||
			errors.Is(parsed, postgres.ErrCheckViolation) ||
			errors.Is(parsed, postgres.ErrUniqViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("mark payment order paid: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOrderValidation
	}
	return nil
}

func (r *MonetizationRepository) makeRefund(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, reason string) error {
	const query = `
		INSERT INTO refund (payment_order_id, amount_minor, kind, reason)
		SELECT id, charged_amount_minor, 'excess_charge', $2
		FROM payment_order
		WHERE id = $1
			AND provider_status = 'succeeded'
			AND charged_amount_minor IS NOT NULL
		ON CONFLICT (payment_order_id) DO NOTHING
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "make refund"),
		slog.String("payment_order_id", orderID.String()),
		slog.String("reason", reason),
	)

	if _, err := tx.Exec(ctx, query, orderID, reason); err != nil {
		return fmt.Errorf("insert refund: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) RecordPendingPayment(ctx context.Context, orderID uuid.UUID, providerPaymentID, providerStatus string, confirmationURL *string) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return r.recordPendingPayment(ctx, tx, orderID, providerPaymentID, providerStatus, confirmationURL)
	})
	if err != nil {
		if errors.Is(err, models.ErrPaymentOrderNotFound) ||
			errors.Is(err, models.ErrPaymentOrderValidation) ||
			errors.Is(err, models.ErrPaymentOperationConflict) {
			return err
		}
		return fmt.Errorf("record pending payment: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) recordPendingPayment(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, providerPaymentID, providerStatus string, confirmationURL *string) error {

	const lockOrder = `
		SELECT status, provider_status, provider_payment_id
		FROM payment_order
		WHERE id = $1
		FOR UPDATE
	`
	var (
		orderStatus           models.PaymentOrderStatus
		currentProviderStatus models.PaymentProviderStatus
		currentPaymentID      *string
	)
	if err := tx.QueryRow(ctx, lockOrder, orderID).Scan(&orderStatus, &currentProviderStatus, &currentPaymentID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPaymentOrderNotFound
		}
		return fmt.Errorf("lock payment order: %w", err)
	}

	if (currentProviderStatus == models.ProviderStatusSucceeded || orderStatus == models.StatusPaid) ||
		(currentPaymentID != nil && *currentPaymentID != providerPaymentID) ||
		(orderStatus != models.StatusProcessing && orderStatus != models.StatusCanceled) {
		return models.ErrPaymentOperationConflict
	}

	const updatePendingPayment = `
		UPDATE payment_order
		SET provider_payment_id = $2,
			provider_status = $3,
			failure_reason = NULL,
			confirmation_url = COALESCE($4, confirmation_url)
		WHERE id = $1
			AND provider_status <> 'succeeded'
			AND (provider_payment_id IS NULL OR provider_payment_id = $2)
	`
	result, err := tx.Exec(ctx, updatePendingPayment, orderID, providerPaymentID, providerStatus, confirmationURL)
	if err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrUniqViolation) {
			return models.ErrPaymentOperationConflict
		}
		if errors.Is(parsed, postgres.ErrCheckViolation) || errors.Is(parsed, postgres.ErrFKViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("record pending payment: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}

func (r *MonetizationRepository) GetProcessingOrders(ctx context.Context, limit int) ([]dto.PaymentOrderToReconcile, error) {
	if limit <= 0 {
		return nil, models.ErrPaymentOrderValidation
	}
	const query = `
        WITH candidates AS (
            SELECT po.id
            FROM payment_order po
            WHERE po.reconcile_after <= now()
                AND (
                    (
                        po.status = 'processing' AND po.provider_status <> 'succeeded'
                        AND po.updated_at < now() - interval '1 minute'
                    )
                    OR (
                        po.status = 'paid' AND po.purpose = 'subscription_period'
                        AND EXISTS (
                            SELECT 1 FROM subscription_period sp
                            WHERE sp.payment_order_id = po.id AND sp.activation_processed_at IS NULL
                        )
                        AND NOT EXISTS (SELECT 1 FROM refund WHERE payment_order_id = po.id)
                    )
                )
            ORDER BY po.reconcile_after, po.id
            LIMIT $1
            FOR UPDATE OF po SKIP LOCKED
        )
        UPDATE payment_order po
        SET reconcile_after = now() + interval '1 minute'
        FROM candidates c
        WHERE po.id = c.id
        RETURNING po.id, po.provider, COALESCE(po.provider_payment_id, '')
    `

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get processing orders"),
	)

	rows, err := r.pool.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("get processing orders: query: %w", err)
	}
	defer rows.Close()

	orders := make([]dto.PaymentOrderToReconcile, 0)

	for rows.Next() {
		var order dto.PaymentOrderToReconcile

		if err := rows.Scan(&order.OrderID, &order.Provider, &order.ProviderPaymentID); err != nil {
			return nil, fmt.Errorf("get processing orders: scan: %w", err)
		}

		orders = append(orders, order)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get processing orders: rows: %w", err)
	}

	return orders, nil
}

func (r *MonetizationRepository) RefundPaidOrder(ctx context.Context, orderID uuid.UUID, reason string) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const getPaidOrder = `
			SELECT provider_status
			FROM payment_order
			WHERE id = $1 AND status = 'paid'
			FOR UPDATE
		`
		var providerStatus models.PaymentProviderStatus
		if err := tx.QueryRow(ctx, getPaidOrder, orderID).Scan(&providerStatus); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderValidation
			}
			return fmt.Errorf("get paid order to refund: %w", err)
		}
		if providerStatus != models.ProviderStatusSucceeded {
			return models.ErrPaymentOrderValidation
		}

		return r.makeRefund(ctx, tx, orderID, reason)
	})
	if err != nil {
		return fmt.Errorf("refund paid order: %w", err)
	}

	return nil
}

func (r *MonetizationRepository) FailPayment(ctx context.Context, orderID uuid.UUID, providerStatus string, reason string) error {
	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "fail payment"),
		slog.String("order_id", orderID.String()),
		slog.String("provider_status", providerStatus),
		slog.String("reason", reason),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return r.failPayment(ctx, tx, orderID, providerStatus, reason)
	})
	if err != nil {
		if errors.Is(err, models.ErrPaymentOrderNotFound) ||
			errors.Is(err, models.ErrPaymentOrderValidation) ||
			errors.Is(err, models.ErrPaymentOperationConflict) {
			return err
		}
		return fmt.Errorf("fail payment: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) failPayment(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, providerStatus, reason string) error {
	if err := r.failPaymentOrder(ctx, tx, orderID, providerStatus, reason); err != nil {
		return err
	}
	return disableRejectedPaymentMethod(ctx, tx, orderID, providerStatus, reason)
}

func (r *MonetizationRepository) failPaymentOrder(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, providerStatus, reason string) error {

	const lockOrder = `
		SELECT status, provider_status, failure_reason
		FROM payment_order
		WHERE id = $1
		FOR UPDATE
	`
	var (
		orderStatus           models.PaymentOrderStatus
		currentProviderStatus models.PaymentProviderStatus
		currentFailure        *string
	)
	err := tx.QueryRow(ctx, lockOrder, orderID).Scan(&orderStatus, &currentProviderStatus, &currentFailure)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPaymentOrderNotFound
		}
		return fmt.Errorf("lock payment order: %w", err)
	}

	if currentProviderStatus == models.ProviderStatusSucceeded {
		return models.ErrPaymentOperationConflict
	}

	if orderStatus == models.StatusFailed || orderStatus == models.StatusCanceled {
		if currentProviderStatus == models.PaymentProviderStatus(providerStatus) &&
			currentFailure != nil &&
			*currentFailure == reason {
			// ничего не делаем на дублирование провала заказа
			return nil
		}
		if orderStatus == models.StatusFailed {
			return models.ErrPaymentOperationConflict
		}

		const saveCanceledOrderFailure = `
			UPDATE payment_order
			SET provider_status = $2, failure_reason = $3
			WHERE id = $1 AND status = 'canceled' AND provider_status <> 'succeeded'
		`
		result, err := tx.Exec(ctx, saveCanceledOrderFailure, orderID, providerStatus, reason)
		if err != nil {
			return fmt.Errorf("save failed provider result for canceled order: %w", err)
		}
		if result.RowsAffected() != 1 {
			return models.ErrPaymentOperationConflict
		}
		return nil
	}

	if orderStatus != models.StatusPending && orderStatus != models.StatusProcessing {
		return models.ErrPaymentOrderValidation
	}

	const updateOrder = `
		UPDATE payment_order
		SET status = 'failed',
			provider_status = $2,
			failure_reason = $3
		WHERE id = $1
			AND status IN ('pending', 'processing')
			AND provider_status <> 'succeeded'
	`
	result, err := tx.Exec(ctx, updateOrder, orderID, providerStatus, reason)
	if err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrCheckViolation) || errors.Is(parsed, postgres.ErrFKViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("mark payment order failed: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}

func failOrder(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	const query = `UPDATE payment_order SET status = 'failed' WHERE id = $1 AND status IN ('pending', 'processing')`
	if _, err := tx.Exec(ctx, query, orderID); err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrCheckViolation) || errors.Is(parsed, postgres.ErrFKViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("mark payment order failed: %w", err)
	}
	return nil
}

func disableRejectedPaymentMethod(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, providerStatus, reason string) error {
	if providerStatus != paymentprovider.StatusCanceled {
		return nil
	}
	switch reason {
	case models.PaymentFailurePermissionRevoked, models.PaymentFailureCardExpired, models.PaymentFailureMethodRestricted:
	default:
		return nil
	}

	const query = `
		UPDATE payment_method pm
		SET disabled_at = COALESCE(pm.disabled_at, now()), is_default = false
		FROM payment_order po
		WHERE po.id = $1 AND po.provider = 'yookassa'
			AND pm.id = po.payment_method_id AND pm.user_id = po.payer_id
			AND pm.provider = po.provider
	`
	if _, err := tx.Exec(ctx, query, orderID); err != nil {
		return fmt.Errorf("disable rejected payment method: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) CancelExpiredOrders(ctx context.Context, limit int, processingTimeout time.Duration) (int, error) {
	var canceledCount int

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "cancel expired orders"),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const query = `
			SELECT po.id, po.purpose
			FROM payment_order po
			WHERE po.status IN ('pending', 'processing')
				AND (po.provider <> 'yookassa' OR po.status = 'pending')
				AND po.expires_at IS NOT NULL
				AND po.expires_at <= now()
				AND po.provider_status <> 'succeeded'
				AND (
					po.status = 'pending'
					OR (
						po.status = 'processing'
						AND po.updated_at < now() - ($1 * interval '1 second')
					)
				)
			ORDER BY po.expires_at, po.id
			LIMIT $2
			FOR UPDATE OF po SKIP LOCKED
		`

		rows, err := tx.Query(ctx, query, processingTimeout.Seconds(), limit)
		if err != nil {
			return fmt.Errorf("get expired payment orders: %w", err)
		}

		var orders []models.PaymentOrder

		for rows.Next() {
			var order models.PaymentOrder
			if err := rows.Scan(&order.ID, &order.Purpose); err != nil {
				rows.Close()
				return fmt.Errorf("scan expired order ID: %w", err)
			}

			orders = append(orders, order)
		}

		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate expired orders: %w", err)
		}
		rows.Close()

		for _, order := range orders {
			if err := cancelOrderTx(ctx, tx, order.ID); err != nil {
				return err
			}

			if order.Purpose == models.PurposeSubscriptionPeriod {
				if err := r.failSubscriptionPurchase(ctx, tx, order.ID); err != nil {
					return err
				}
			}
			canceledCount++
		}

		return nil
	})

	if err != nil {
		return 0, fmt.Errorf("cancel expired payment orders: %w", err)
	}

	return canceledCount, nil
}

func cancelOrderTx(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	const lockOrder = `
		SELECT status, provider_status
		FROM payment_order
		WHERE id = $1
		FOR UPDATE
	`
	var (
		orderStatus    models.PaymentOrderStatus
		providerStatus models.PaymentProviderStatus
	)
	err := tx.QueryRow(ctx, lockOrder, orderID).Scan(&orderStatus, &providerStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPaymentOrderNotFound
		}
		return fmt.Errorf("lock payment order: %w", err)
	}

	switch orderStatus {
	case models.StatusCanceled:
		return nil
	case models.StatusPaid, models.StatusFailed:
		return models.ErrForbiddenUpdate
	case models.StatusPending, models.StatusProcessing:
	default:
		return models.ErrPaymentOrderValidation
	}
	if providerStatus == models.ProviderStatusSucceeded {
		return models.ErrForbiddenUpdate
	}

	const updateOrder = `
		UPDATE payment_order
		SET status = 'canceled',
			canceled_at = now()
		WHERE id = $1
			AND status IN ('pending', 'processing')
			AND provider_status <> 'succeeded'
	`

	result, err := tx.Exec(ctx, updateOrder, orderID)
	if err != nil {
		return fmt.Errorf("update payment order status: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrForbiddenUpdate
	}
	return nil
}

func uniqueUUIDs(ids []uuid.UUID) []uuid.UUID {
	result := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))

	for _, id := range ids {
		if _, exists := seen[id]; exists {
			continue
		}

		seen[id] = struct{}{}
		result = append(result, id)
	}

	return result
}
