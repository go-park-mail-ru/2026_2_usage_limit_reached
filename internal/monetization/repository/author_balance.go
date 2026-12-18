package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const authorBalanceQuery = `
	WITH entries AS (
		SELECT COALESCE(SUM(amount_minor), 0) AS total
		FROM author_balance_entry
		WHERE author_id = $1
	), payouts AS (
		SELECT
			COALESCE(SUM(amount_minor) FILTER (WHERE status IN ('pending', 'processing')), 0) AS reserved,
			COALESCE(SUM(amount_minor) FILTER (WHERE status = 'succeeded'), 0) AS withdrawn
		FROM payout_order
		WHERE author_id = $1
	)
	SELECT (e.total - p.reserved - p.withdrawn)::bigint, p.withdrawn::bigint, 'RUB'
	FROM author a
	CROSS JOIN entries e
	CROSS JOIN payouts p
	WHERE a.id = $1
`

func scanAuthorBalance(row pgx.Row) (*dto.AuthorBalance, error) {
	balance := &dto.AuthorBalance{}
	if err := row.Scan(&balance.AvailableMinor, &balance.WithdrawnMinor, &balance.Currency); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrAuthorNotFound
		}
		return nil, fmt.Errorf("get author balance: %w", err)
	}
	return balance, nil
}

func (r *MonetizationRepository) GetAuthorBalance(ctx context.Context, authorID uuid.UUID) (*dto.AuthorBalance, error) {
	return scanAuthorBalance(r.pool.QueryRow(ctx, authorBalanceQuery, authorID))
}

func (r *MonetizationRepository) CreatePayoutOrder(ctx context.Context, authorID uuid.UUID, gatewayID string, req dto.CreatePayoutRequest) (*models.PayoutOrder, error) {
	if authorID == uuid.Nil ||
		gatewayID == "" ||
		req.RequestKey == uuid.Nil ||
		req.AmountMinor < payoutprovider.MinAmountMinor ||
		req.AmountMinor > payoutprovider.MaxAmountMinor {
		return nil, models.ErrPaymentOrderValidation
	}

	var order *models.PayoutOrder
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		method := &models.PayoutMethod{}
		const lockAuthor = `
			SELECT payout_account_id, payout_gateway_id, payout_card_last4, payout_card_type, payout_consent_at
			FROM author
			WHERE id = $1
			FOR UPDATE
		`
		if err := tx.QueryRow(ctx, lockAuthor, authorID).Scan(
			&method.Token,
			&method.GatewayID,
			&method.Last4,
			&method.CardType,
			&method.ConsentAt,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrAuthorNotFound
			}
			return fmt.Errorf("lock payout author: %w", err)
		}

		payout := tx.QueryRow(ctx, `SELECT `+payoutColumns+` FROM payout_order p WHERE p.author_id = $1 AND p.request_key = $2`, authorID, req.RequestKey)
		existing, err := scanPayout(payout)
		if err == nil {
			if existing.AmountMinor != req.AmountMinor {
				return models.ErrIdempotencyKeyReused
			}
			order = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get payout request: %w", err)
		}

		if method.Token == nil ||
			*method.Token == "" ||
			method.GatewayID == nil ||
			*method.GatewayID != gatewayID ||
			method.ConsentAt == nil {
			return dto.ErrPayoutMethodRequired
		}

		balance, err := scanAuthorBalance(tx.QueryRow(ctx, authorBalanceQuery, authorID))
		if err != nil {
			return err
		}
		if balance.AvailableMinor < req.AmountMinor {
			return dto.ErrInsufficientBalance
		}

		const insert = `
			INSERT INTO payout_order (
				author_id, gateway_id, request_key, amount_minor, payout_token, card_last4, card_type
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`
		var id uuid.UUID
		if err := tx.QueryRow(ctx, insert,
			authorID,
			gatewayID,
			req.RequestKey,
			req.AmountMinor,
			method.Token,
			method.Last4,
			method.CardType,
		).Scan(&id); err != nil {
			return fmt.Errorf("reserve author withdrawal: %w", err)
		}
		order, err = scanPayout(tx.QueryRow(ctx, `SELECT `+payoutColumns+` FROM payout_order p WHERE p.id = $1`, id))
		return err
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}
