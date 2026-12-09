package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	reasonOrderCanceled  = "order_canceled"
	reasonAmountMismatch = "amount_mismatch"
)

func (r *MonetizationRepository) CreateDonationWithPayment(ctx context.Context, req dto.CreateDonationWithPayment) (*models.Donation, *models.PaymentOrder, error) {

	order := &models.PaymentOrder{}
	donation := &models.Donation{
		DonorID:     req.DonorID,
		AuthorID:    req.AuthorID,
		Message:     req.Message,
		IsAnonymous: req.IsAnonymous,
	}

	r.logger.DebugContext(ctx, "executing donation and payment transaction",
		slog.String("op", "create donation with payment"),
		slog.String("donor_id", req.DonorID.String()),
		slog.String("author_id", req.AuthorID.String()),
		slog.String("request_key", req.RequestKey),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const insertOrder = `
			INSERT INTO payment_order (
				payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
				provider, payment_method_id, expires_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $8, $9)
			ON CONFLICT (payer_id, request_key) DO NOTHING
			RETURNING
				id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
				provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
				failure_reason, completed_at, confirmation_url, payment_method_id,
				expires_at, paid_at, canceled_at, created_at, updated_at
		`

		err := tx.QueryRow(ctx, insertOrder,
			req.DonorID, req.RequestKey, models.PurposeDonation, models.OriginManual,
			req.AmountMinor, req.Currency, req.Provider, req.PaymentMethodID, req.ExpiresAt,
		).Scan(
			&order.ID, &order.PayerID, &order.RequestKey, &order.Purpose, &order.Origin,
			&order.ExpectedAmountMinor, &order.Currency, &order.Status,
			&order.Provider, &order.ProviderPaymentID, &order.ProviderStatus, &order.ChargedAmountMinor,
			&order.ChargedCurrency, &order.FailureReason, &order.CompletedAt, &order.ConfirmationURL,
			&order.PaymentMethodID,
			&order.ExpiresAt, &order.PaidAt, &order.CanceledAt, &order.CreatedAt, &order.UpdatedAt,
		)

		switch {
		case err == nil:
			if err := validatePaymentMethod(ctx, tx, req.DonorID, req.Provider, req.PaymentMethodID); err != nil {
				return err
			}
		case errors.Is(err, pgx.ErrNoRows):
			order, err = getExistingOrder(ctx, tx, req)
			if err != nil {
				return err
			}
		default:
			parsedErr := postgres.ParseError(err)
			if errors.Is(parsedErr, postgres.ErrFKViolation) ||
				errors.Is(parsedErr, postgres.ErrCheckViolation) ||
				errors.Is(parsedErr, postgres.ErrUniqViolation) {
				return fmt.Errorf("%w: %w", models.ErrPaymentOrderValidation, parsedErr)
			}
			return fmt.Errorf("insert payment order: %w", err)
		}

		donation.PaymentOrderID = order.ID
		const insertDonation = `
			INSERT INTO donation (
				payment_order_id, donor_id, author_id, message, is_anonymous
			)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (payment_order_id) DO NOTHING
			RETURNING created_at, updated_at
		`
		err = tx.QueryRow(ctx, insertDonation,
			order.ID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous,
		).Scan(&donation.CreatedAt, &donation.UpdatedAt)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			parsedErr := postgres.ParseError(err)
			if errors.Is(parsedErr, postgres.ErrFKViolation) ||
				errors.Is(parsedErr, postgres.ErrCheckViolation) ||
				errors.Is(parsedErr, postgres.ErrUniqViolation) {
				return models.ErrDonationValidation
			}
			return fmt.Errorf("insert donation: %w", err)
		}

		const getExistingDonation = `
			SELECT donor_id, author_id, message, is_anonymous, created_at, updated_at
			FROM donation
			WHERE payment_order_id = $1
		`
		err = tx.QueryRow(ctx, getExistingDonation, order.ID).Scan(
			&donation.DonorID, &donation.AuthorID, &donation.Message, &donation.IsAnonymous,
			&donation.CreatedAt, &donation.UpdatedAt,
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrDonationNotFound
			}
			return fmt.Errorf("get existing donation: %w", err)
		}
		if donation.DonorID != req.DonorID ||
			donation.AuthorID != req.AuthorID ||
			!equalOptionalPtr(donation.Message, req.Message) ||
			donation.IsAnonymous != req.IsAnonymous {
			return models.ErrIdempotencyKeyReused
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, models.ErrDonationValidation) ||
			errors.Is(err, models.ErrDonationNotFound) ||
			errors.Is(err, models.ErrIdempotencyKeyReused) ||
			errors.Is(err, models.ErrPaymentOrderValidation) {
			return nil, nil, err
		}
		parsedErr := postgres.ParseError(err)
		if errors.Is(parsedErr, postgres.ErrFKViolation) ||
			errors.Is(parsedErr, postgres.ErrCheckViolation) ||
			errors.Is(parsedErr, postgres.ErrUniqViolation) {
			return nil, nil, models.ErrDonationValidation
		}
		return nil, nil, fmt.Errorf("create donation and payment transaction: %w", err)
	}

	return donation, order, nil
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

func getExistingOrder(ctx context.Context, tx pgx.Tx, req dto.CreateDonationWithPayment) (*models.PaymentOrder, error) {
	const getOrder = `
		SELECT
			id, payer_id, request_key, purpose, origin, expected_amount_minor, currency, status,
			provider, provider_payment_id, provider_status, charged_amount_minor, charged_currency,
			failure_reason, completed_at, confirmation_url, payment_method_id,
			expires_at, paid_at, canceled_at, created_at, updated_at
		FROM payment_order
		WHERE payer_id = $1 AND request_key = $2
		FOR UPDATE
	`

	order := &models.PaymentOrder{}
	err := tx.QueryRow(ctx, getOrder, req.DonorID, req.RequestKey).Scan(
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
		&order.PaymentMethodID,
		&order.ExpiresAt, &order.PaidAt, &order.CanceledAt, &order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrPaymentOrderNotFound
		}
		return nil, fmt.Errorf("get existing payment order: %w", err)
	}

	if order.PayerID != req.DonorID ||
		order.Purpose != models.PurposeDonation ||
		order.Origin != models.OriginManual ||
		order.ExpectedAmountMinor != req.AmountMinor ||
		order.Currency != req.Currency ||
		order.Provider != req.Provider ||
		!equalOptionalPtr(order.PaymentMethodID, req.PaymentMethodID) {
		return nil, models.ErrIdempotencyKeyReused
	}

	return order, nil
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
				failure_reason, completed_at, confirmation_url, payment_method_id,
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
			&order.PaymentMethodID,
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

		if order.Status != models.StatusPending ||
			order.ProviderStatus != models.ProviderStatusCreated ||
			order.ProviderPaymentID != nil {
			return nil
		}
		if err := validatePaymentMethod(ctx, tx, order.PayerID, order.Provider, order.PaymentMethodID); err != nil {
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
			payment_method_id,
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
			&order.PaymentMethodID,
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
			failure_reason, completed_at, confirmation_url, payment_method_id,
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
		&order.PaymentMethodID,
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
	const lockOrder = `
		SELECT
			status, purpose, payer_id, provider, expected_amount_minor, currency,
			provider_payment_id, provider_status, charged_amount_minor, charged_currency, completed_at
		FROM payment_order
		WHERE id = $1
		FOR UPDATE
	`

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "complete successful payment"),
		slog.String("order_id", payment.OrderID.String()),
		slog.String("provider_payment_id", payment.ProviderPaymentID),
	)

	requireRefund := false
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var order models.PaymentOrder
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
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return fmt.Errorf("lock payment order: %w", err)
		}

		if order.ProviderPaymentID != nil && *order.ProviderPaymentID != payment.ProviderPaymentID {
			return models.ErrPaymentOperationConflict
		}

		if order.ProviderStatus == models.ProviderStatusSucceeded {
			sameResult := equalOptionalPtr(order.ProviderPaymentID, &payment.ProviderPaymentID) &&
				equalOptionalPtr(order.ChargedAmountMinor, &payment.ChargedAmountMinor) &&
				equalOptionalPtr(order.ChargedCurrency, &payment.ChargedCurrency) &&
				order.CompletedAt != nil && order.CompletedAt.Equal(payment.CompletedAt)
			if !sameResult {
				return models.ErrPaymentOperationConflict
			}
			paymentMethodData := dto.SubscriptionPaymentMethod{
				OrderID:       payment.OrderID,
				UserID:        order.PayerID,
				Provider:      order.Provider,
				PaymentMethod: payment.PaymentMethod,
			}
			switch order.Status {
			case models.StatusCanceled:
				requireRefund = true
				return r.makeRefund(ctx, tx, payment.OrderID, reasonOrderCanceled)
			case models.StatusFailed:
				if order.ExpectedAmountMinor != payment.ChargedAmountMinor || order.Currency != payment.ChargedCurrency {
					requireRefund = true
					return r.makeRefund(ctx, tx, payment.OrderID, reasonAmountMismatch)
				}
				return models.ErrPaymentOperationConflict
			case models.StatusPaid:
				if order.Purpose == models.PurposeSubscriptionPeriod {
					return r.saveSubscriptionPaymentMethod(ctx, tx, paymentMethodData)
				}
				return nil
			default:
				return models.ErrPaymentOperationConflict
			}
		}

		if err := saveSuccessfulPayment(ctx, tx, payment); err != nil {
			return err
		}

		switch order.Status {
		case models.StatusCanceled:
			requireRefund = true
			return r.makeRefund(ctx, tx, payment.OrderID, reasonOrderCanceled)
		case models.StatusPaid:
			return models.ErrPaymentOperationConflict
		case models.StatusPending, models.StatusProcessing, models.StatusFailed:
			// Соответствующий поздний успех может восстановить неудачный заказ
		default:
			return models.ErrPaymentOrderValidation
		}

		if order.ExpectedAmountMinor != payment.ChargedAmountMinor || order.Currency != payment.ChargedCurrency {
			if order.Status == models.StatusPending || order.Status == models.StatusProcessing {
				if err := failOrder(ctx, tx, payment.OrderID); err != nil {
					return err
				}
			}
			requireRefund = true
			return r.makeRefund(ctx, tx, payment.OrderID, reasonAmountMismatch)
		}

		if order.Purpose == models.PurposeSubscriptionPeriod {
			paymentMethodData := dto.SubscriptionPaymentMethod{
				OrderID:       payment.OrderID,
				UserID:        order.PayerID,
				Provider:      order.Provider,
				PaymentMethod: payment.PaymentMethod,
			}
			if err := r.saveSubscriptionPaymentMethod(ctx, tx, paymentMethodData); err != nil {
				return err
			}
		}
		return markOrderPaid(ctx, tx, payment)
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

func (r *MonetizationRepository) saveSubscriptionPaymentMethod(ctx context.Context, tx pgx.Tx, paymentMethod dto.SubscriptionPaymentMethod) error {
	if paymentMethod.PaymentMethod == nil || !paymentMethod.PaymentMethod.Saved {
		return nil
	}

	method, err := upsertPaymentMethod(ctx, tx, paymentMethod.UserID, paymentMethod.Provider, *paymentMethod.PaymentMethod)
	if err != nil {
		return fmt.Errorf("save payment method for subscription purchase: %w", err)
	}

	const updateOrder = `
		UPDATE payment_order
		SET payment_method_id = $2
		WHERE id = $1
	`
	result, err := tx.Exec(ctx, updateOrder, paymentMethod.OrderID, method.ID)
	if err != nil {
		parsed := postgres.ParseError(err)
		if errors.Is(parsed, postgres.ErrFKViolation) || errors.Is(parsed, postgres.ErrCheckViolation) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("link payment method to payment order: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrPaymentOrderNotFound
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

func (r *MonetizationRepository) RecordPendingPayment(ctx context.Context, orderID uuid.UUID, providerPaymentID, providerStatus string) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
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
			(orderStatus != models.StatusProcessing && orderStatus != models.StatusCanceled) ||
			(currentPaymentID != nil && currentProviderStatus == models.PaymentProviderStatus(providerStatus)) {
			return models.ErrPaymentOperationConflict
		}

		const updatePendingPayment = `
			UPDATE payment_order
			SET provider_payment_id = $2,
				provider_status = $3,
				failure_reason = NULL
			WHERE id = $1
				AND provider_status <> 'succeeded'
				AND (provider_payment_id IS NULL OR provider_payment_id = $2)
		`
		result, err := tx.Exec(ctx, updatePendingPayment, orderID, providerPaymentID, providerStatus)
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

func (r *MonetizationRepository) GetProcessingOrders(ctx context.Context, limit int) ([]dto.PaymentOrderToReconcile, error) {
	const query = `
		SELECT id, provider, provider_payment_id
		FROM payment_order
		WHERE status = 'processing'
			AND provider_status <> 'succeeded'
			AND provider_payment_id IS NOT NULL
			AND updated_at < now() - interval '1 minute'
		ORDER BY updated_at, id
		LIMIT $1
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

func (r *MonetizationRepository) CancelExpiredOrders(ctx context.Context, limit int, processingTimeout time.Duration) (int, error) {
	var canceledCount int

	r.logger.DebugContext(ctx, "executing transaction",
		slog.String("op", "cancel expired orders"),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const query = `
			SELECT po.id
			FROM payment_order po
			WHERE po.status IN ('pending', 'processing')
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

		var orderIDs []uuid.UUID

		for rows.Next() {
			var orderID uuid.UUID
			if err := rows.Scan(&orderID); err != nil {
				rows.Close()
				return fmt.Errorf("scan expired order ID: %w", err)
			}

			orderIDs = append(orderIDs, orderID)
		}

		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate expired orders: %w", err)
		}
		rows.Close()

		for _, orderID := range orderIDs {
			if err := cancelOrderTx(ctx, tx, orderID); err != nil {
				return err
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
