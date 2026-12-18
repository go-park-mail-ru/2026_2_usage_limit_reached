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
			user_id, provider, provider_method_id, method_type
		)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (provider, provider_method_id) DO UPDATE SET
			method_type = EXCLUDED.method_type
		WHERE payment_method.user_id = EXCLUDED.user_id
		RETURNING
			id, user_id, provider, provider_method_id, method_type,
			disabled_at, created_at, updated_at
	`

	method, err := scanPaymentMethod(queryer.QueryRow(ctx, query,
		userID, provider, info.ProviderMethodID, info.MethodType,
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
			id, user_id, provider, provider_method_id, method_type,
			disabled_at, created_at, updated_at
		FROM payment_method
		WHERE user_id = $1 AND disabled_at IS NULL
		ORDER BY created_at DESC, id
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
			id, user_id, provider, provider_method_id, method_type,
			disabled_at, created_at, updated_at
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

func (r *MonetizationRepository) DisablePaymentMethod(ctx context.Context, userID, paymentMethodID uuid.UUID) error {
	const query = `
		UPDATE payment_method
		SET disabled_at = COALESCE(disabled_at, now())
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
		&method.DisabledAt, &method.CreatedAt, &method.UpdatedAt,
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
