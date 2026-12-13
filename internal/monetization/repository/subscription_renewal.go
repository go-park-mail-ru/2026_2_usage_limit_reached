package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type renewalPeriod struct {
	subscriptionID  uuid.UUID
	previousOrderID uuid.UUID
	periodEnd       time.Time
}

func (r *MonetizationRepository) CreateSubscriptionRenewalOrders(ctx context.Context, provider string, limit int) ([]dto.SubscriptionRenewal, error) {
	if limit <= 0 {
		return nil, models.ErrPaymentOrderValidation
	}

	var renewals []dto.SubscriptionRenewal
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var err error
		renewals, err = getRenewalsAwaitingActivation(ctx, tx, provider, limit)
		if err != nil {
			return err
		}

		var cursor *renewalPeriod
		for len(renewals) < limit {
			periods, err := lockDueRenewalPeriods(ctx, tx, cursor, limit-len(renewals))
			if err != nil {
				return err
			}
			if len(periods) == 0 {
				break
			}
			for _, period := range periods {
				renewal, err := r.prepareSubscriptionRenewal(ctx, tx, provider, period)
				if err != nil {
					return err
				}
				if renewal != nil {
					renewals = append(renewals, *renewal)
				}
			}
			cursor = &periods[len(periods)-1]
		}
		return nil
	})
	if err != nil {
		return nil, mapSubscriptionPurchaseTransactionError(fmt.Errorf("create subscription renewals: %w", err))
	}
	return renewals, nil
}

func getRenewalsAwaitingActivation(ctx context.Context, tx pgx.Tx, provider string, limit int) ([]dto.SubscriptionRenewal, error) {
	const query = `
		SELECT po.id, s.id, st.author_id
		FROM payment_order po
		JOIN subscription_period sp ON sp.payment_order_id = po.id
		JOIN subscription s ON s.id = sp.subscription_id
		JOIN billing_plan bp ON bp.id = sp.billing_plan_id
		JOIN subscription_type st ON st.id = bp.subscription_type_id
		WHERE po.origin = 'auto_renewal' AND po.provider = $1 AND po.status = 'paid'
			AND po.request_key LIKE 'renewal:%'
			AND sp.activation_processed_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM refund WHERE payment_order_id = po.id)
		ORDER BY po.created_at, po.id
		LIMIT $2
	`
	rows, err := tx.Query(ctx, query, provider, limit)
	if err != nil {
		return nil, fmt.Errorf("select paid renewals awaiting activation: %w", err)
	}
	defer rows.Close()

	var renewals []dto.SubscriptionRenewal
	for rows.Next() {
		renewal := dto.SubscriptionRenewal{Paid: true}
		if err := rows.Scan(&renewal.OrderID, &renewal.SubscriptionID, &renewal.AuthorID); err != nil {
			return nil, fmt.Errorf("scan paid renewal: %w", err)
		}
		renewals = append(renewals, renewal)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read paid renewals: %w", err)
	}
	return renewals, nil
}

func lockDueRenewalPeriods(ctx context.Context, tx pgx.Tx, cursor *renewalPeriod, limit int) ([]renewalPeriod, error) {
	const query = `
		SELECT s.id, previous.payment_order_id, previous.period_end
		FROM subscription s
		JOIN LATERAL (
			SELECT spe.payment_order_id, spe.period_end
			FROM subscription_period_with_end spe
			JOIN payment_order po ON po.id = spe.payment_order_id
			WHERE spe.subscription_id = s.id AND spe.revoked_at IS NULL AND po.status = 'paid'
			ORDER BY spe.period_start DESC, spe.payment_order_id DESC
			LIMIT 1
		) previous ON previous.period_end <= now()
		WHERE s.status = 'active' AND s.cancellation_requested_at IS NULL
			AND s.payment_method_id IS NOT NULL
				AND EXISTS (
					SELECT 1 FROM billing_plan bp
					JOIN subscription_type st ON st.id = bp.subscription_type_id
					WHERE bp.id = s.billing_plan_id AND st.retired_at IS NULL
				)
			AND ($1::timestamptz IS NULL OR (previous.period_end, s.id) > ($1, $2::uuid))
		ORDER BY previous.period_end, s.id
		LIMIT $3
		FOR UPDATE OF s SKIP LOCKED
	`
	var (
		afterEnd *time.Time
		afterID  uuid.UUID
	)
	if cursor != nil {
		afterEnd, afterID = &cursor.periodEnd, cursor.subscriptionID
	}

	rows, err := tx.Query(ctx, query, afterEnd, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("lock due subscription periods: %w", err)
	}
	defer rows.Close()

	var periods []renewalPeriod
	for rows.Next() {
		var period renewalPeriod
		if err := rows.Scan(&period.subscriptionID, &period.previousOrderID, &period.periodEnd); err != nil {
			return nil, fmt.Errorf("scan due subscription period: %w", err)
		}
		periods = append(periods, period)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read due subscription periods: %w", err)
	}
	return periods, nil
}

func (r *MonetizationRepository) prepareSubscriptionRenewal(ctx context.Context, tx pgx.Tx, provider string, period renewalPeriod) (*dto.SubscriptionRenewal, error) {
	const termsQuery = `
		SELECT s.user_id, s.billing_plan_id, s.payment_method_id, bp.amount_minor, bp.currency, st.author_id
		FROM subscription s
		JOIN billing_plan bp ON bp.id = s.billing_plan_id
		JOIN subscription_type st ON st.id = bp.subscription_type_id
		JOIN payment_method pm ON pm.id = s.payment_method_id
			AND pm.user_id = s.user_id AND pm.provider = $2 AND pm.disabled_at IS NULL
		WHERE s.id = $1 AND bp.interval_unit = 'day' AND bp.interval_count = 30 AND bp.currency = 'RUB' AND st.retired_at IS NULL
	`

	var (
		payerID, planID, methodID, authorID uuid.UUID
		amountMinor                         int64
		currency                            string
	)
	err := tx.QueryRow(ctx, termsQuery, period.subscriptionID, provider).Scan(
		&payerID, &planID, &methodID, &amountMinor, &currency, &authorID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get subscription renewal terms: %w", err)
	}

	requestKey := "renewal:" + period.subscriptionID.String() + ":" + period.previousOrderID.String()
	const existingOrderQuery = `SELECT id, status FROM payment_order WHERE payer_id = $1 AND request_key = $2`
	var (
		existingID     uuid.UUID
		existingStatus models.PaymentOrderStatus
	)

	err = tx.QueryRow(ctx, existingOrderQuery, payerID, requestKey).Scan(&existingID, &existingStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("get existing subscription renewal: %w", err)
	}
	existing := err == nil
	if existing && (existingStatus == models.StatusPaid || existingStatus == models.StatusFailed || existingStatus == models.StatusCanceled) {
		return nil, nil
	}

	const pendingQuery = `
		SELECT EXISTS (
			SELECT 1 FROM subscription_period sp
			JOIN payment_order po ON po.id = sp.payment_order_id
			WHERE sp.subscription_id = $1 AND po.request_key <> $2
				AND po.status IN ('pending', 'processing')
		)
	`
	var hasPending bool
	if err := tx.QueryRow(ctx, pendingQuery, period.subscriptionID, requestKey).Scan(&hasPending); err != nil {
		return nil, fmt.Errorf("check pending subscription payments: %w", err)
	}
	if hasPending {
		return nil, nil
	}

	if existing {
		return &dto.SubscriptionRenewal{OrderID: existingID, SubscriptionID: period.subscriptionID, AuthorID: authorID}, nil
	}
	order, created, err := r.createOrGetPaymentOrder(ctx, tx, dto.CreatePaymentOrder{
		PayerID:             payerID,
		RequestKey:          requestKey,
		Purpose:             string(models.PurposeSubscriptionPeriod),
		Origin:              string(models.OriginAutoRenewal),
		ExpectedAmountMinor: amountMinor,
		Currency:            currency,
		Provider:            provider,
		PaymentMethodID:     &methodID,
	})
	if err != nil {
		return nil, err
	}

	if created {
		const insertPeriod = `
			INSERT INTO subscription_period (payment_order_id, subscription_id, billing_plan_id, period_start, revoked_at)
			VALUES ($1, $2, $3, GREATEST($4::timestamptz, now()), now())
		`
		if _, err := tx.Exec(ctx, insertPeriod, order.ID, period.subscriptionID, planID, period.periodEnd); err != nil {
			return nil, fmt.Errorf("create subscription renewal period: %w", err)
		}
	}
	return &dto.SubscriptionRenewal{OrderID: order.ID, SubscriptionID: period.subscriptionID, AuthorID: authorID}, nil
}
