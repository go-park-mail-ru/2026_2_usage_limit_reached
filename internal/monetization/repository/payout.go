package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *MonetizationRepository) GetPayoutMethod(ctx context.Context, authorID uuid.UUID) (*models.PayoutMethod, error) {
	const query = `
		SELECT payout_account_id, payout_gateway_id, payout_card_last4, payout_card_type, payout_consent_at
		FROM author
		WHERE id = $1
	`
	method := &models.PayoutMethod{}
	if err := r.pool.QueryRow(ctx, query, authorID).Scan(
		&method.Token,
		&method.GatewayID,
		&method.Last4,
		&method.CardType,
		&method.ConsentAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrAuthorNotFound
		}
		return nil, fmt.Errorf("get author payout method: %w", err)
	}
	return method, nil
}

func (r *MonetizationRepository) BindPayoutMethod(ctx context.Context, authorID uuid.UUID, gatewayID string, req dto.BindPayoutMethodRequest) error {
	if !req.Consent || authorID == uuid.Nil || gatewayID == "" || req.PayoutToken == "" {
		return models.ErrPaymentOrderValidation
	}
	const query = `
		UPDATE author
		SET payout_provider = 'yookassa', payout_account_id = $2, payout_gateway_id = $3,
			payout_card_last4 = $4, payout_card_type = $5, payout_consent_at = now()
		WHERE id = $1
	`

	result, err := r.pool.Exec(ctx, query,
		authorID,
		req.PayoutToken,
		gatewayID,
		req.Last4,
		req.CardType,
	)
	if err != nil {
		if errors.Is(postgres.ParseError(err), postgres.ErrUniqViolation) {
			return models.ErrPaymentOperationConflict
		}
		return fmt.Errorf("bind author payout method: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrAuthorNotFound
	}
	return nil
}

func (r *MonetizationRepository) RevokePayoutMethod(ctx context.Context, authorID uuid.UUID) error {
	const query = `
		UPDATE author
		SET payout_provider = NULL, payout_account_id = NULL, payout_gateway_id = NULL,
			payout_card_last4 = NULL, payout_card_type = NULL, payout_consent_at = NULL
		WHERE id = $1
	`

	result, err := r.pool.Exec(ctx, query, authorID)
	if err != nil {
		return fmt.Errorf("revoke author payout method: %w", err)
	}
	if result.RowsAffected() != 1 {
		return models.ErrAuthorNotFound
	}
	return nil
}

const payoutColumns = `
	p.id, p.request_key, p.author_id, p.gateway_id, p.payout_token, p.amount_minor, p.currency,
	p.status, p.provider_status, p.provider_payout_id, p.processing_started_at, p.completed_at, p.failure_reason,
	p.created_at
`

func scanPayout(row pgx.Row) (*models.PayoutOrder, error) {
	order := &models.PayoutOrder{}
	if err := row.Scan(
		&order.ID,
		&order.RequestKey,
		&order.AuthorID,
		&order.GatewayID,
		&order.Token,
		&order.AmountMinor,
		&order.Currency,
		&order.Status,
		&order.ProviderStatus,
		&order.ProviderPayoutID,
		&order.ProcessingStartedAt,
		&order.CompletedAt,
		&order.FailureReason,
		&order.CreatedAt,
	); err != nil {
		return nil, err
	}
	return order, nil
}

func (r *MonetizationRepository) ClaimPayoutOrders(ctx context.Context, gatewayID string, limit int) ([]*models.PayoutOrder, error) {
	if gatewayID == "" || limit <= 0 {
		return nil, models.ErrPaymentOrderValidation
	}

	var orders []*models.PayoutOrder
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const claim = `
			WITH candidates AS (
				SELECT p.id
				FROM payout_order p
				WHERE p.gateway_id = $1 AND p.status IN ('pending', 'processing') AND p.reconcile_after <= now()
				ORDER BY p.reconcile_after, p.id
				LIMIT $2
				FOR UPDATE OF p SKIP LOCKED
			), claimed AS (
				UPDATE payout_order p
				SET reconcile_after = now() + interval '1 minute'
				FROM candidates c
				WHERE p.id = c.id
				RETURNING p.*
			)
			SELECT
			` + payoutColumns + `
			FROM claimed p
		`
		rows, err := tx.Query(ctx, claim, gatewayID, limit)
		if err != nil {
			return fmt.Errorf("claim payout orders: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			order, err := scanPayout(rows)
			if err != nil {
				return err
			}
			orders = append(orders, order)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return orders, nil
}

func (r *MonetizationRepository) UpdatePayout(ctx context.Context, update dto.PayoutUpdate) error {
	if update.ExternalID == "" || update.ProviderStatus == "" {
		return models.ErrPaymentOrderValidation
	}

	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const lockAuthor = `
			SELECT a.id
			FROM author a
			JOIN payout_order p ON p.author_id = a.id
			WHERE p.id = $1
			FOR UPDATE OF a
		`

		var authorID uuid.UUID
		if err := tx.QueryRow(ctx, lockAuthor, update.OrderID).Scan(&authorID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return fmt.Errorf("lock payout balance: %w", err)
		}

		order, err := scanPayout(tx.QueryRow(ctx, `SELECT `+payoutColumns+` FROM payout_order p WHERE p.id = $1 FOR UPDATE OF p`, update.OrderID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return err
		}
		if order.GatewayID != update.GatewayID || order.AmountMinor != update.AmountMinor || order.Currency != update.Currency {
			return models.ErrPaymentOrderValidation
		}
		if order.ProviderPayoutID != nil && *order.ProviderPayoutID != update.ExternalID {
			return models.ErrPaymentOperationConflict
		}
		if order.Status == models.PayoutSucceeded || order.Status == models.PayoutCanceled {
			if order.ProviderStatus == update.ProviderStatus || update.ProviderStatus == payoutprovider.StatusPending {
				return nil
			}
			return models.ErrPaymentOperationConflict
		}

		status := models.PayoutProcessing
		completedAt := update.CompletedAt
		if update.Confirmed && update.ProviderStatus == payoutprovider.StatusSucceeded {
			if completedAt == nil || completedAt.IsZero() {
				return models.ErrPaymentOrderValidation
			}
			status = models.PayoutSucceeded
		} else {
			completedAt = nil
			if update.Confirmed && update.ProviderStatus == payoutprovider.StatusCanceled {
				status = models.PayoutCanceled
			}
		}

		const save = `
			UPDATE payout_order
			SET provider_payout_id = $2, provider_status = $3, status = $4,
				completed_at = $5, failure_reason = NULLIF($6, '')
			WHERE id = $1
		`
		result, err := tx.Exec(ctx, save,
			order.ID,
			update.ExternalID,
			update.ProviderStatus,
			status,
			completedAt,
			update.FailureReason,
		)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return models.ErrPaymentOperationConflict
		}
		return nil
	})
}

func (r *MonetizationRepository) ListPayoutOrders(ctx context.Context, authorID uuid.UUID, limit int) ([]*models.PayoutOrder, error) {
	const query = `
		SELECT ` + payoutColumns + `
		FROM payout_order p
		WHERE p.author_id = $1
		ORDER BY p.created_at DESC, p.id DESC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, authorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]*models.PayoutOrder, 0)
	for rows.Next() {
		order, err := scanPayout(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return orders, nil
}

func (r *MonetizationRepository) StartPayout(ctx context.Context, id uuid.UUID) error {
	const query = `
		UPDATE payout_order
		SET status = 'processing', processing_started_at = COALESCE(processing_started_at, now())
		WHERE id = $1 AND provider_payout_id IS NULL AND (
			status = 'pending' OR (status = 'processing' AND processing_started_at > now() - interval '24 hours')
		)
	`
	result, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("start payout: %w", err)
	}
	if result.RowsAffected() == 0 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}

func (r *MonetizationRepository) CancelUnsentPayout(ctx context.Context, id uuid.UUID) error {
	const query = `
		UPDATE payout_order
		SET status = 'canceled', failure_reason = 'author_unavailable'
		WHERE id = $1 AND status = 'pending' AND processing_started_at IS NULL
	`
	result, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("cancel unsent payout: %w", err)
	}
	if result.RowsAffected() == 0 {
		return models.ErrPaymentOperationConflict
	}
	return nil
}
