package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/jackc/pgx/v5"
)

func (r *MonetizationRepository) ClaimRefunds(ctx context.Context, provider string, limit int) ([]*models.Refund, error) {
	if limit <= 0 || provider == "" {
		return nil, models.ErrPaymentOrderValidation
	}
	const query = `
		WITH candidates AS (
			SELECT r.id FROM refund r
			JOIN payment_order po ON po.id = r.payment_order_id
			WHERE r.status IN ('pending', 'processing') AND r.reconcile_after <= now()
				AND po.provider = $1 AND po.provider_status = 'succeeded'
			ORDER BY r.reconcile_after, r.id
			LIMIT $2 
			FOR UPDATE OF r SKIP LOCKED
		), claimed AS (
			UPDATE refund r
			SET status = 'processing', processing_started_at = COALESCE(r.processing_started_at, now()),
				reconcile_after = now() + interval '1 minute'
			FROM candidates c 
			WHERE r.id = c.id
			RETURNING r.*
		)
		SELECT r.id, r.payment_order_id, po.provider, po.provider_payment_id, r.external_refund_id,
				r.amount_minor, po.charged_currency, r.reason, r.status, r.provider_status, r.processing_started_at
		FROM claimed r 
		JOIN payment_order po ON po.id = r.payment_order_id
	`
	rows, err := r.pool.Query(ctx, query, provider, limit)
	if err != nil {
		return nil, fmt.Errorf("claim refunds: %w", err)
	}
	defer rows.Close()

	var refunds []*models.Refund
	for rows.Next() {
		refund := &models.Refund{}
		if err := rows.Scan(
			&refund.ID, &refund.PaymentOrderID, &refund.Provider, &refund.ProviderPaymentID,
			&refund.ExternalRefundID, &refund.AmountMinor, &refund.Currency, &refund.Reason,
			&refund.Status, &refund.ProviderStatus, &refund.ProcessingStartedAt,
		); err != nil {
			return nil, fmt.Errorf("scan claimed refund: %w", err)
		}
		refunds = append(refunds, refund)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed refunds: %w", err)
	}
	return refunds, nil
}

func (r *MonetizationRepository) UpdateRefund(ctx context.Context, update dto.RefundUpdate) error {
	if update.ExternalRefundID == "" || update.ProviderStatus == "" {
		return models.ErrPaymentOrderValidation
	}
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const lockRefund = `
			SELECT r.status, r.external_refund_id, po.provider, po.provider_payment_id,
					r.amount_minor, po.charged_currency, r.provider_status
			FROM refund r 
			JOIN payment_order po ON po.id = r.payment_order_id
			WHERE r.id = $1 
			FOR UPDATE OF r
		`

		var (
			status                                        models.RefundStatus
			externalID                                    *string
			provider, paymentID, currency, providerStatus string
			amount                                        int64
		)
		if err := tx.QueryRow(ctx, lockRefund, update.RefundID).Scan(
			&status,
			&externalID,
			&provider,
			&paymentID,
			&amount,
			&currency,
			&providerStatus,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return fmt.Errorf("lock refund: %w", err)
		}
		if provider != update.Provider || paymentID != update.ProviderPaymentID || amount != update.AmountMinor || currency != update.Currency {
			return models.ErrPaymentOrderValidation
		}
		if externalID != nil && *externalID != update.ExternalRefundID {
			return models.ErrPaymentOperationConflict
		}
		if status == models.RefundSucceeded || status == models.RefundFailed {
			if providerStatus == update.ProviderStatus || update.ProviderStatus == paymentprovider.StatusPending {
				return nil
			}
			return models.ErrPaymentOperationConflict
		}

		nextStatus := models.RefundProcessing
		var completedAt *time.Time
		if update.Confirmed {
			switch update.ProviderStatus {
			case paymentprovider.StatusSucceeded:
				nextStatus = models.RefundSucceeded
				now := time.Now().UTC()
				completedAt = &now
			case paymentprovider.StatusCanceled:
				nextStatus = models.RefundFailed
			}
		}

		const saveRefund = `
			UPDATE refund SET external_refund_id = $2, provider_status = $3,
				status = $4, completed_at = $5, failure_reason = NULLIF($6, '')
			WHERE id = $1
		`

		result, err := tx.Exec(ctx, saveRefund,
			update.RefundID,
			update.ExternalRefundID,
			update.ProviderStatus,
			nextStatus,
			completedAt,
			update.FailureReason,
		)
		if err != nil {
			return fmt.Errorf("save refund result: %w", err)
		}
		if result.RowsAffected() != 1 {
			return models.ErrPaymentOperationConflict
		}
		if nextStatus == models.RefundFailed {
			return restoreAuthorRefund(ctx, tx, update.RefundID)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("update refund: %w", err)
	}
	return nil
}
