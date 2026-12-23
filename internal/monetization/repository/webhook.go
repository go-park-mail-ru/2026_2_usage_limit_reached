package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *MonetizationRepository) GetSubscriptionAuthorByPayment(ctx context.Context, orderID uuid.UUID) (uuid.UUID, error) {
	const query = `
		SELECT st.author_id 
		FROM subscription_period sp
		JOIN billing_plan bp ON bp.id = sp.billing_plan_id
		JOIN subscription_type st ON st.id = bp.subscription_type_id
		WHERE sp.payment_order_id = $1
	`
	var authorID uuid.UUID
	if err := r.pool.QueryRow(ctx, query, orderID).Scan(&authorID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, models.ErrSubscriptionTargetNotFound
		}
		return uuid.Nil, fmt.Errorf("get subscription author by payment: %w", err)
	}
	return authorID, nil
}

func (r *MonetizationRepository) ApplyPaymentWebhook(ctx context.Context, event dto.VerifiedPaymentWebhook) error {
	switch event.EventKind {
	case paymentprovider.WebhookPaymentSucceeded, paymentprovider.WebhookPaymentCanceled:
	default:
		return models.ErrPaymentOrderValidation
	}

	eventID := event.EventKind + ":" + event.Payment.ProviderPaymentID
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		const insertEvent = `
			INSERT INTO provider_webhook_event (provider, external_event_id, event_kind)
			VALUES ($1, $2, $3) ON CONFLICT (provider, external_event_id) DO NOTHING
		`
		if _, err := tx.Exec(ctx, insertEvent, event.Provider, eventID, event.EventKind); err != nil {
			return fmt.Errorf("register payment webhook: %w", err)
		}

		const lockEvent = `SELECT event_kind, processed_at FROM provider_webhook_event WHERE provider = $1 AND external_event_id = $2 FOR UPDATE`
		var (
			storedKind  string
			processedAt *time.Time
		)
		if err := tx.QueryRow(ctx, lockEvent, event.Provider, eventID).Scan(&storedKind, &processedAt); err != nil {
			return fmt.Errorf("lock payment webhook: %w", err)
		}
		if storedKind != event.EventKind {
			return models.ErrPaymentOperationConflict
		}
		if processedAt != nil {
			return nil
		}

		const lockOrder = `
			SELECT provider, provider_payment_id, expected_amount_minor, currency, status, purpose, provider_status
			FROM payment_order WHERE id = $1 FOR UPDATE
		`
		order := models.PaymentOrder{ID: event.Payment.OrderID}
		if err := tx.QueryRow(ctx, lockOrder, order.ID).Scan(
			&order.Provider,
			&order.ProviderPaymentID,
			&order.ExpectedAmountMinor,
			&order.Currency, &order.Status,
			&order.Purpose,
			&order.ProviderStatus,
		); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrPaymentOrderNotFound
			}
			return fmt.Errorf("lock webhook payment order: %w", err)
		}
		if order.Provider != event.Provider {
			return models.ErrPaymentOrderValidation
		}
		if order.ProviderPaymentID != nil && *order.ProviderPaymentID != event.Payment.ProviderPaymentID {
			return models.ErrPaymentOperationConflict
		}
		if event.Payment.ProviderStatus != paymentprovider.StatusSucceeded &&
			(order.ExpectedAmountMinor != event.Payment.ChargedAmountMinor ||
				order.Currency != event.Payment.ChargedCurrency) {
			return models.ErrPaymentOrderValidation
		}
		if err := r.applyWebhookPayment(ctx, tx, order, event); err != nil {
			return err
		}

		const markProcessed = `UPDATE provider_webhook_event SET processed_at = now() WHERE provider = $1 AND external_event_id = $2 AND processed_at IS NULL`
		result, err := tx.Exec(ctx, markProcessed, event.Provider, eventID)
		if err != nil {
			return fmt.Errorf("mark payment webhook processed: %w", err)
		}
		if result.RowsAffected() != 1 {
			return models.ErrPaymentOperationConflict
		}
		return nil
	})

	if err != nil {
		return fmt.Errorf("apply payment webhook: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) applyWebhookPayment(ctx context.Context, tx pgx.Tx, order models.PaymentOrder, event dto.VerifiedPaymentWebhook) error {
	switch event.Payment.ProviderStatus {
	case paymentprovider.StatusSucceeded:
		refund, err := r.completeSuccessfulPayment(ctx, tx, event.Payment)
		if err != nil {
			return err
		}
		if order.Purpose != models.PurposeSubscriptionPeriod {
			return nil
		}

		if refund {
			return r.failSubscriptionPurchase(ctx, tx, order.ID)
		}

		return r.finishWebhookSubscription(ctx, tx, order.ID, event.SubscriptionAuthorUnavailable)
	case paymentprovider.StatusCanceled:
		if order.Status == models.StatusPaid || order.ProviderStatus == models.ProviderStatusSucceeded {
			return models.ErrPaymentOperationConflict
		}
		if order.Status != models.StatusFailed {
			if err := r.recordPendingPayment(ctx, tx, order.ID, event.Payment.ProviderPaymentID, paymentprovider.StatusCanceled, nil); err != nil {
				return err
			}
		} else if order.ProviderPaymentID == nil {
			return models.ErrPaymentOperationConflict
		}

		reason := strings.TrimSpace(event.FailureReason)
		if reason == "" {
			reason = "payment rejected by provider"
		}
		if err := r.failPayment(ctx, tx, order.ID, event.Payment.ProviderStatus, reason); err != nil {
			return err
		}
		if order.Purpose == models.PurposeSubscriptionPeriod {
			return r.failSubscriptionPurchase(ctx, tx, order.ID)
		}

		return nil
	default:
		return models.ErrPaymentOrderValidation
	}
}

func (r *MonetizationRepository) finishWebhookSubscription(ctx context.Context, tx pgx.Tx, orderID uuid.UUID, authorUnavailable bool) error {
	const query = `SELECT subscription_id, activation_processed_at FROM subscription_period WHERE payment_order_id = $1`
	var (
		subscriptionID uuid.UUID
		processedAt    *time.Time
	)
	if err := tx.QueryRow(ctx, query, orderID).Scan(&subscriptionID, &processedAt); err != nil {
		return fmt.Errorf("get webhook subscription activation: %w", err)
	}
	if processedAt != nil {
		return nil
	}

	reason := "author_unavailable"
	if !authorUnavailable {
		if _, err := r.activateSubscription(ctx, tx, orderID); err == nil {
			return nil
		} else if !errors.Is(err, models.ErrSubscriptionChanged) {
			return err
		}
		reason = "subscription_activation_failed"
	}

	if err := r.cancelSubscription(ctx, tx, subscriptionID); err != nil {
		return err
	}
	return r.makeRefund(ctx, tx, orderID, reason)
}
