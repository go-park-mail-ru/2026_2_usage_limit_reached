package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *MonetizationRepository) CreateOrUpdatePaymentMethod(ctx context.Context, userID uuid.UUID, provider string, info dto.PaymentMethodInfo) (*models.PaymentMethod, error) {
	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "create or update payment method"),
		slog.String("user_id", userID.String()),
		slog.String("provider", provider),
	)

	return upsertPaymentMethod(ctx, r.pool, userID, provider, info)
}

type paymentMethodQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func upsertPaymentMethod(ctx context.Context, queryer paymentMethodQueryer, userID uuid.UUID, provider string, info dto.PaymentMethodInfo) (*models.PaymentMethod, error) {
	const query = `
		INSERT INTO payment_method (
			user_id, provider, provider_method_id, method_type, title,
			card_first6, card_last4, card_type, card_expiry_month, card_expiry_year
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (provider, provider_method_id) DO UPDATE SET
			method_type = EXCLUDED.method_type,
			title = EXCLUDED.title,
			card_first6 = EXCLUDED.card_first6,
			card_last4 = EXCLUDED.card_last4,
			card_type = EXCLUDED.card_type,
			card_expiry_month = EXCLUDED.card_expiry_month,
			card_expiry_year = EXCLUDED.card_expiry_year
		WHERE payment_method.user_id = EXCLUDED.user_id
		RETURNING
			id, user_id, provider, provider_method_id, method_type, title,
			card_first6, card_last4, card_type, card_expiry_month, card_expiry_year,
			is_default, disabled_at, created_at, updated_at
	`

	method, err := scanPaymentMethod(queryer.QueryRow(ctx, query,
		userID, provider, info.ProviderMethodID, info.MethodType, info.Title,
		info.CardFirst6, info.CardLast4, info.CardType, info.CardExpiryMonth, info.CardExpiryYear,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, models.ErrPaymentMethodConflict
	}
	if err != nil {
		return nil, paymentMethodWriteError("create or update payment method", err)
	}
	return method, nil
}

func (r *MonetizationRepository) GetPaymentMethodsByUser(ctx context.Context, userID uuid.UUID) ([]*models.PaymentMethod, error) {
	const query = `
		SELECT
			id, user_id, provider, provider_method_id, method_type, title,
			card_first6, card_last4, card_type, card_expiry_month, card_expiry_year,
			is_default, disabled_at, created_at, updated_at
		FROM payment_method
		WHERE user_id = $1 AND disabled_at IS NULL
		ORDER BY is_default DESC, created_at DESC, id
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get payment methods by user"),
		slog.String("user_id", userID.String()),
	)

	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("get payment methods by user: query: %w", err)
	}
	defer rows.Close()

	methods := make([]*models.PaymentMethod, 0)
	for rows.Next() {
		method, err := scanPaymentMethod(rows)
		if err != nil {
			return nil, fmt.Errorf("get payment methods by user: scan: %w", err)
		}
		methods = append(methods, method)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get payment methods by user: rows: %w", err)
	}
	return methods, nil
}

func (r *MonetizationRepository) GetPaymentMethodByIDForUser(ctx context.Context, userID, paymentMethodID uuid.UUID) (*models.PaymentMethod, error) {
	const query = `
		SELECT
			id, user_id, provider, provider_method_id, method_type, title,
			card_first6, card_last4, card_type, card_expiry_month, card_expiry_year,
			is_default, disabled_at, created_at, updated_at
		FROM payment_method
		WHERE id = $1 AND user_id = $2 AND disabled_at IS NULL
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get payment method by id for user"),
		slog.String("user_id", userID.String()),
		slog.String("payment_method_id", paymentMethodID.String()),
	)

	method, err := scanPaymentMethod(r.pool.QueryRow(ctx, query, paymentMethodID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, models.ErrPaymentMethodNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get payment method by id for user: %w", err)
	}
	return method, nil
}

func (r *MonetizationRepository) SetDefaultPaymentMethod(ctx context.Context, userID, paymentMethodID uuid.UUID) error {
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const lockUser = `SELECT id FROM "user" WHERE id = $1 FOR UPDATE`
		var lockedUserID uuid.UUID
		if err := tx.QueryRow(ctx, lockUser, userID).Scan(&lockedUserID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentMethodNotFound
			}
			return fmt.Errorf("lock user for default payment method: %w", err)
		}

		const getProvider = `
			SELECT provider
			FROM payment_method
			WHERE id = $1 AND user_id = $2 AND disabled_at IS NULL
			FOR UPDATE
		`
		var provider string
		if err := tx.QueryRow(ctx, getProvider, paymentMethodID, userID).Scan(&provider); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentMethodNotFound
			}
			return fmt.Errorf("get payment method to set default: %w", err)
		}

		const unsetPreviousDefault = `
			UPDATE payment_method
			SET is_default = false
			WHERE user_id = $1 AND provider = $2
				AND disabled_at IS NULL AND is_default = true AND id <> $3
		`
		if _, err := tx.Exec(ctx, unsetPreviousDefault, userID, provider, paymentMethodID); err != nil {
			return paymentMethodWriteError("unset previous default payment method", err)
		}

		const setDefault = `
			UPDATE payment_method
			SET is_default = true
			WHERE id = $1 AND user_id = $2 AND disabled_at IS NULL
		`
		result, err := tx.Exec(ctx, setDefault, paymentMethodID, userID)
		if err != nil {
			return paymentMethodWriteError("set default payment method", err)
		}
		if result.RowsAffected() != 1 {
			return models.ErrPaymentMethodNotFound
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, models.ErrPaymentMethodNotFound) || errors.Is(err, models.ErrPaymentMethodConflict) || errors.Is(err, models.ErrPaymentMethodValidation) {
			return err
		}
		return fmt.Errorf("set default payment method: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) DisablePaymentMethod(ctx context.Context, userID, paymentMethodID uuid.UUID) error {
	const query = `
		UPDATE payment_method
		SET disabled_at = COALESCE(disabled_at, now()),
			is_default = false
		WHERE id = $1 AND user_id = $2
		RETURNING id
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "disable payment method"),
		slog.String("user_id", userID.String()),
		slog.String("payment_method_id", paymentMethodID.String()),
	)

	var disabledID uuid.UUID
	if err := r.pool.QueryRow(ctx, query, paymentMethodID, userID).Scan(&disabledID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPaymentMethodNotFound
		}
		return paymentMethodWriteError("disable payment method", err)
	}
	return nil
}

type paymentMethodScanner interface {
	Scan(dest ...any) error
}

func scanPaymentMethod(row paymentMethodScanner) (*models.PaymentMethod, error) {
	method := &models.PaymentMethod{}
	err := row.Scan(
		&method.ID, &method.UserID, &method.Provider, &method.ProviderMethodID, &method.MethodType,
		&method.Title, &method.CardFirst6, &method.CardLast4, &method.CardType,
		&method.CardExpiryMonth, &method.CardExpiryYear, &method.IsDefault, &method.DisabledAt,
		&method.CreatedAt, &method.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return method, nil
}

func paymentMethodWriteError(op string, err error) error {
	parsedErr := postgres.ParseError(err)
	if errors.Is(parsedErr, postgres.ErrFKViolation) || errors.Is(parsedErr, postgres.ErrCheckViolation) {
		return fmt.Errorf("%w: %w", models.ErrPaymentMethodValidation, err)
	}
	if errors.Is(parsedErr, postgres.ErrUniqViolation) {
		return fmt.Errorf("%w: %w", models.ErrPaymentMethodConflict, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}
