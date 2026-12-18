package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func lockBalanceAuthor(ctx context.Context, tx pgx.Tx, authorID uuid.UUID) error {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT id
		FROM author
		WHERE id = $1
		FOR UPDATE
	`, authorID).Scan(&id); err != nil {
		return fmt.Errorf("lock balance author: %w", err)
	}
	return nil
}

func creditAuthorIncome(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	if err := recordAuthorIncome(ctx, tx, orderID); err != nil {
		return err
	}
	return adjustAuthorRefund(ctx, tx, orderID)
}

func recordAuthorIncome(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	const source = `
		SELECT COALESCE(d.author_id, st.author_id), po.author_amount_minor
		FROM payment_order po
		LEFT JOIN donation d ON d.payment_order_id = po.id
		LEFT JOIN subscription_period sp ON sp.payment_order_id = po.id
		LEFT JOIN billing_plan bp ON bp.id = sp.billing_plan_id
		LEFT JOIN subscription_type st ON st.id = bp.subscription_type_id
		WHERE po.id = $1
			AND po.status = 'paid'
			AND po.provider_status = 'succeeded'
			AND po.currency = 'RUB' AND po.charged_currency = 'RUB'
			AND po.charged_amount_minor = po.expected_amount_minor
			AND (po.purpose = 'donation' OR sp.activation_processed_at IS NOT NULL)
	`

	var (
		authorID uuid.UUID
		net      int64
	)
	if err := tx.QueryRow(ctx, source, orderID).Scan(&authorID, &net); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrPaymentOrderValidation
		}
		return fmt.Errorf("get author income source: %w", err)
	}
	if err := lockBalanceAuthor(ctx, tx, authorID); err != nil {
		return err
	}

	const credit = `
		INSERT INTO author_balance_entry (author_id, payment_order_id, kind, amount_minor)
		VALUES ($1, $2, 'income', $3)
		ON CONFLICT (payment_order_id, kind) DO NOTHING
	`
	if _, err := tx.Exec(
		ctx,
		credit,
		authorID,
		orderID,
		net,
	); err != nil {
		return fmt.Errorf("credit author income: %w", err)
	}
	return nil
}

func adjustAuthorRefund(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error {
	const source = `
		SELECT r.id, r.status, e.author_id, e.amount_minor
		FROM refund r
		JOIN author_balance_entry e ON e.payment_order_id = r.payment_order_id AND e.kind = 'income'
		WHERE r.payment_order_id = $1
	`

	var (
		refundID, authorID uuid.UUID
		status             models.RefundStatus
		net                int64
	)
	if err := tx.QueryRow(ctx, source, orderID).Scan(&refundID, &status, &authorID, &net); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("get author refund source: %w", err)
	}
	if status == models.RefundFailed {
		return restoreAuthorRefund(ctx, tx, refundID)
	}
	if err := lockBalanceAuthor(ctx, tx, authorID); err != nil {
		return err
	}

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM author_balance_entry WHERE refund_id = $1 AND kind = 'refund')	`, refundID).
		Scan(&exists); err != nil {
		return fmt.Errorf("check author refund entry: %w", err)
	}
	if exists {
		return nil
	}

	balance, err := scanAuthorBalance(tx.QueryRow(ctx, authorBalanceQuery, authorID))
	if err != nil {
		return err
	}
	debit := min(net, max(balance.AvailableMinor, 0))

	const write = `
		INSERT INTO author_balance_entry (
			author_id, payment_order_id, refund_id, kind, amount_minor, platform_covered_minor
		)
		VALUES ($1, $2, $3, 'refund', $4, $5)
	`
	if _, err := tx.Exec(ctx, write,
		authorID,
		orderID,
		refundID,
		-debit,
		net-debit,
	); err != nil {
		return fmt.Errorf("debit author refund: %w", err)
	}
	return nil
}

func restoreAuthorRefund(ctx context.Context, tx pgx.Tx, refundID uuid.UUID) error {
	const source = `
		SELECT author_id, payment_order_id, -amount_minor
		FROM author_balance_entry
		WHERE refund_id = $1 AND kind = 'refund'
	`

	var (
		authorID, orderID uuid.UUID
		amount            int64
	)
	if err := tx.QueryRow(ctx, source, refundID).Scan(&authorID, &orderID, &amount); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("get author refund debit: %w", err)
	}
	if err := lockBalanceAuthor(ctx, tx, authorID); err != nil {
		return err
	}

	const write = `
		INSERT INTO author_balance_entry (author_id, payment_order_id, refund_id, kind, amount_minor)
		VALUES ($1, $2, $3, 'refund_reversal', $4)
		ON CONFLICT (payment_order_id, kind) DO NOTHING
	`
	if _, err := tx.Exec(ctx, write,
		authorID,
		orderID,
		refundID,
		amount,
	); err != nil {
		return fmt.Errorf("restore author refund debit: %w", err)
	}
	return nil
}
