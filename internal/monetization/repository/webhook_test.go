package repository

import (
	"context"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func repoWebhook(status string) dto.VerifiedPaymentWebhook {
	return dto.VerifiedPaymentWebhook{Provider: "yookassa", EventKind: "payment." + status, Payment: dto.PaymentToComplete{OrderID: repoTestOrderID, ProviderPaymentID: repoTestExternalID, ProviderStatus: status, ChargedAmountMinor: 15000, ChargedCurrency: "RUB", CompletedAt: repoTestTime}}
}
func repoWebhookOrder(status models.PaymentOrderStatus, purpose models.PaymentOrderPurpose) *models.PaymentOrder {
	return &models.PaymentOrder{ID: repoTestOrderID, PayerID: repoTestPayerID, Provider: "yookassa", ExpectedAmountMinor: 15000, Currency: "RUB", Status: status, Purpose: purpose, ProviderStatus: models.ProviderStatusCreated}
}
func expectWebhookEvent(pool pgxmock.PgxPoolIface, event dto.VerifiedPaymentWebhook, processed bool) {
	id := event.EventKind + ":" + event.Payment.ProviderPaymentID
	count := int64(1)
	var done any
	if processed {
		count = 0
		done = ptr(repoTestTime)
	}
	pool.ExpectExec(`INSERT INTO provider_webhook_event.*ON CONFLICT \(provider, external_event_id\) DO NOTHING`).WithArgs(event.Provider, id, event.EventKind).WillReturnResult(pgxmock.NewResult("INSERT", count))
	pool.ExpectQuery(`SELECT event_kind, processed_at FROM provider_webhook_event.*FOR UPDATE`).WithArgs(event.Provider, id).WillReturnRows(pgxmock.NewRows([]string{"kind", "processed_at"}).AddRow(event.EventKind, done))
}
func expectWebhookOrder(pool pgxmock.PgxPoolIface, order *models.PaymentOrder) {
	pool.ExpectQuery(`SELECT provider, provider_payment_id, expected_amount_minor, currency, status, purpose, provider_status.*FOR UPDATE`).WithArgs(order.ID).WillReturnRows(pgxmock.NewRows([]string{"provider", "external_id", "amount", "currency", "status", "purpose", "provider_status"}).AddRow(order.Provider, order.ProviderPaymentID, order.ExpectedAmountMinor, order.Currency, order.Status, order.Purpose, order.ProviderStatus))
}
func expectWebhookProcessed(pool pgxmock.PgxPoolIface, event dto.VerifiedPaymentWebhook) {
	pool.ExpectExec(`UPDATE provider_webhook_event SET processed_at`).WithArgs(event.Provider, event.EventKind+":"+event.Payment.ProviderPaymentID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
}
func expectWebhookSuccessfulWrite(pool pgxmock.PgxPoolIface, event dto.VerifiedPaymentWebhook) {
	p := event.Payment
	pool.ExpectExec("UPDATE payment_order").WithArgs(p.OrderID, p.ProviderPaymentID, p.ProviderStatus, p.ChargedAmountMinor, p.ChargedCurrency, p.CompletedAt).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
}

func TestRepository_ApplyPaymentWebhook_Success(t *testing.T) {
	for _, tt := range []struct {
		name                                                                                                                 string
		duplicate, wrongProvider, wrongID, amountMismatch, currencyMismatch, writeError, markError, commitError, failedOrder bool
	}{
		{name: "success committed with event"},
		{name: "late success restores locally failed order", failedOrder: true},
		{name: "duplicate produces no payment updates", duplicate: true},
		{name: "provider mismatch rolls back event", wrongProvider: true},
		{name: "external ID mismatch rolls back event", wrongID: true},
		{name: "amount mismatch queues refund without credit", amountMismatch: true},
		{name: "currency mismatch queues refund without credit", currencyMismatch: true},
		{name: "payment error rolls back event", writeError: true},
		{name: "event completion failure rolls back payment", markError: true},
		{name: "commit failure is returned", commitError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			event := repoWebhook(paymentprovider.StatusSucceeded)
			order := repoWebhookOrder(models.StatusProcessing, models.PurposeDonation)
			if tt.failedOrder {
				order.Status = models.StatusFailed
				order.ProviderStatus = "not_found"
			}
			if tt.wrongProvider {
				order.Provider = "mock"
			}
			if tt.wrongID {
				order.ProviderPaymentID = ptr("another-payment")
			}
			if tt.amountMismatch {
				event.Payment.ChargedAmountMinor = 14999
			}
			if tt.currencyMismatch {
				order.Currency = "USD"
			}
			repoExpectBegin(pool)
			expectWebhookEvent(pool, event, tt.duplicate)
			failed := tt.wrongProvider || tt.wrongID || tt.writeError || tt.markError
			if !tt.duplicate {
				expectWebhookOrder(pool, order)
				if !tt.wrongProvider && !tt.wrongID {
					pool.ExpectQuery(`SELECT\s+status, purpose, payer_id, provider`).WithArgs(repoTestOrderID).WillReturnRows(repoPaymentLockRow(order))
					if tt.writeError {
						p := event.Payment
						pool.ExpectExec("UPDATE payment_order").WithArgs(p.OrderID, p.ProviderPaymentID, p.ProviderStatus, p.ChargedAmountMinor, p.ChargedCurrency, p.CompletedAt).WillReturnError(repoTestDBErr)
					} else {
						expectWebhookSuccessfulWrite(pool, event)
						if tt.amountMismatch || tt.currencyMismatch {
							pool.ExpectExec("UPDATE payment_order SET status = 'failed'").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
							pool.ExpectExec("INSERT INTO refund").WithArgs(repoTestOrderID, reasonAmountMismatch).WillReturnResult(pgxmock.NewResult("INSERT", 1))
							expectNoAuthorRefund(pool, repoTestOrderID)
						} else {
							pool.ExpectExec("UPDATE payment_order SET status = 'paid'").WithArgs(repoTestOrderID, event.Payment.ChargedAmountMinor, event.Payment.ChargedCurrency).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
							expectAuthorIncome(pool, repoTestOrderID, 15000)
						}
						if tt.markError {
							pool.ExpectExec("UPDATE provider_webhook_event").WithArgs("yookassa", event.EventKind+":"+repoTestExternalID).WillReturnError(repoTestDBErr)
						} else {
							expectWebhookProcessed(pool, event)
						}
					}
				}
			}
			if failed {
				repoExpectRollback(pool)
			} else if tt.commitError {
				pool.ExpectCommit().WillReturnError(repoTestDBErr)
				pool.ExpectRollback()
			} else {
				repoExpectCommit(pool)
			}
			err := repo.ApplyPaymentWebhook(context.Background(), event)
			if tt.wrongProvider {
				require.ErrorIs(t, err, models.ErrPaymentOrderValidation)
			} else if tt.wrongID {
				require.ErrorIs(t, err, models.ErrPaymentOperationConflict)
			} else if failed || tt.commitError {
				require.ErrorIs(t, err, repoTestDBErr)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestRepository_ApplyPaymentWebhook_Canceled(t *testing.T) {
	for _, tt := range []struct {
		name, status string
		local        models.PaymentOrderStatus
		subscription bool
		mismatch     bool
		conflict     bool
	}{
		{name: "canceled donation fails once", status: paymentprovider.StatusCanceled, local: models.StatusProcessing},
		{name: "canceled subscription cleans pending purchase", status: paymentprovider.StatusCanceled, local: models.StatusProcessing, subscription: true},
		{name: "cancellation cannot overwrite success", status: paymentprovider.StatusCanceled, local: models.StatusPaid, conflict: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			event := repoWebhook(tt.status)
			event.FailureReason = "canceled_by_user"
			order := repoWebhookOrder(tt.local, models.PurposeDonation)
			if tt.subscription {
				order.Purpose = models.PurposeSubscriptionPeriod
			}
			if tt.local == models.StatusPaid {
				order.ProviderStatus = models.ProviderStatusSucceeded
				order.ProviderPaymentID = ptr(repoTestExternalID)
			}
			if tt.mismatch {
				event.Payment.ChargedAmountMinor++
			}
			repoExpectBegin(pool)
			expectWebhookEvent(pool, event, false)
			expectWebhookOrder(pool, order)
			if !tt.conflict && !tt.mismatch {
				if tt.local != models.StatusPaid {
					pool.ExpectQuery("SELECT status, provider_status, provider_payment_id").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "external_id"}).AddRow(order.Status, order.ProviderStatus, order.ProviderPaymentID))
					pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, repoTestExternalID, tt.status, (*string)(nil)).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					if tt.status == "canceled" {
						pool.ExpectQuery("SELECT status, provider_status, failure_reason").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "reason"}).AddRow(models.StatusProcessing, models.ProviderStatusCanceled, nil))
						pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, "canceled", "canceled_by_user").WillReturnResult(pgxmock.NewResult("UPDATE", 1))
						if tt.subscription {
							subID := uuid.New()
							pool.ExpectQuery("SELECT s.id, s.status").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"id", "status"}).AddRow(subID, "pending"))
							pool.ExpectExec("UPDATE subscription_period").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
							pool.ExpectExec("UPDATE subscription").WithArgs(subID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
						}
					}
				}
				expectWebhookProcessed(pool, event)
				repoExpectCommit(pool)
			} else {
				repoExpectRollback(pool)
			}
			err := repo.ApplyPaymentWebhook(context.Background(), event)
			if tt.conflict {
				require.ErrorIs(t, err, models.ErrPaymentOperationConflict)
			} else if tt.mismatch {
				require.ErrorIs(t, err, models.ErrPaymentOrderValidation)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func expectWebhookActivationOrder(pool pgxmock.PgxPoolIface, subID, planID, methodID uuid.UUID, status, tierStatus string) {
	pool.ExpectQuery("FROM payment_order po").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{
		"order_status", "method_id", "subscription_id", "plan_id", "period_start", "subscription_status", "tier_id", "tier_name", "tier_status", "amount", "currency", "period_end", "activation_processed_at",
	}).AddRow(models.StatusPaid, &methodID, subID, planID, repoTestTime, status, uuid.New(), "Bronze", tierStatus, int64(15000), "RUB", repoTestTime.AddDate(0, 0, 30), nil))
	pool.ExpectQuery(laterActivePeriodQuery).WithArgs(subID, repoTestTime).WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
}

func TestRepository_ApplyPaymentWebhook_Subscription(t *testing.T) {
	for _, tt := range []struct {
		name                                                                        string
		alreadyPaid, alreadyActivated, authorUnavailable, canceled, activationError bool
		archived, blocked                                                           bool
	}{
		{name: "first successful payment saves card and activates atomically"},
		{name: "worker confirmed payment before webhook", alreadyPaid: true},
		{name: "recovered event cannot reactivate completed period", alreadyPaid: true, alreadyActivated: true},
		{name: "unavailable author uses refund compensation", authorUnavailable: true},
		{name: "canceled subscription uses refund compensation", canceled: true},
		{name: "activation database error rolls back all writes", activationError: true},
		{name: "renewal paid after archival is refunded", archived: true, blocked: true},
		{name: "paid before archival activates despite delayed webhook", archived: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			event := repoWebhook(paymentprovider.StatusSucceeded)
			event.SubscriptionAuthorUnavailable = tt.authorUnavailable
			info := &dto.PaymentMethodInfo{Saved: true, ProviderMethodID: "saved-token", MethodType: "bank_card", CardLast4: ptr("1234")}
			event.Payment.PaymentMethod = info
			order := repoWebhookOrder(models.StatusProcessing, models.PurposeSubscriptionPeriod)
			order.SavePaymentMethod = true
			subID, planID, methodID := uuid.New(), uuid.New(), uuid.New()
			if tt.alreadyPaid {
				order.Status = models.StatusPaid
				order.ProviderStatus = models.ProviderStatusSucceeded
				order.ProviderPaymentID = ptr(repoTestExternalID)
				order.ChargedAmountMinor = ptr(int64(15000))
				order.ChargedCurrency = ptr("RUB")
				order.CompletedAt = ptr(repoTestTime)
				order.SavedPaymentMethodID = &methodID
			}
			repoExpectBegin(pool)
			expectWebhookEvent(pool, event, false)
			expectWebhookOrder(pool, order)
			pool.ExpectQuery(`SELECT\s+status, purpose, payer_id, provider`).WithArgs(repoTestOrderID).WillReturnRows(repoPaymentLockRow(order))
			if !tt.alreadyPaid {
				expectWebhookSuccessfulWrite(pool, event)
				pool.ExpectBegin()
				pool.ExpectQuery("INSERT INTO payment_method").WithArgs(repoTestPayerID, "yookassa", info.ProviderMethodID, info.MethodType, info.Title, info.CardFirst6, info.CardLast4, info.CardType, info.CardExpiryMonth, info.CardExpiryYear).
					WillReturnRows(pgxmock.NewRows(repoMethodColumns).AddRow(methodID, repoTestPayerID, "yookassa", info.ProviderMethodID, info.MethodType, info.Title, info.CardFirst6, info.CardLast4, info.CardType, info.CardExpiryMonth, info.CardExpiryYear, false, nil, repoTestTime, repoTestTime))
				pool.ExpectExec("UPDATE payment_order SET saved_payment_method_id").WithArgs(repoTestOrderID, methodID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				pool.ExpectCommit()
				pool.ExpectExec("UPDATE payment_order SET status = 'paid'").WithArgs(repoTestOrderID, int64(15000), "RUB").WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}
			var processed any
			if tt.alreadyActivated {
				processed = ptr(repoTestTime)
			}
			pool.ExpectQuery("SELECT subscription_id, activation_processed_at").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"id", "processed_at"}).AddRow(subID, processed))
			if !tt.alreadyActivated {
				if tt.activationError {
					pool.ExpectQuery("FROM payment_order po").WithArgs(repoTestOrderID).WillReturnError(repoTestDBErr)
				} else if tt.authorUnavailable || tt.canceled || tt.blocked {
					status := "pending"
					reason := "author_unavailable"
					if tt.canceled {
						status = "canceled"
						reason = "subscription_activation_failed"
						expectWebhookActivationOrder(pool, subID, planID, methodID, status, dto.TierStatusOpen)
					}
					if tt.blocked {
						status = "active"
						reason = "subscription_activation_failed"
						expectWebhookActivationOrder(pool, subID, planID, methodID, status, dto.TierStatusArchived)
						pool.ExpectQuery(`po.origin = 'auto_renewal' AND po.completed_at >= st.retired_at`).WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"blocked"}).AddRow(true))
					}
					pool.ExpectQuery("SELECT status FROM subscription").WithArgs(subID).WillReturnRows(pgxmock.NewRows([]string{"status"}).AddRow(status))
					if !tt.canceled {
						pool.ExpectExec("UPDATE subscription SET status = 'canceled'").WithArgs(subID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					}
					pool.ExpectExec("UPDATE subscription_period").WithArgs(subID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					pool.ExpectExec("INSERT INTO refund").WithArgs(repoTestOrderID, reason).WillReturnResult(pgxmock.NewResult("INSERT", 1))
					expectNoAuthorRefund(pool, repoTestOrderID)
				} else {
					tierStatus := dto.TierStatusOpen
					if tt.archived {
						tierStatus = dto.TierStatusArchived
					}
					expectWebhookActivationOrder(pool, subID, planID, methodID, "pending", tierStatus)
					if tt.archived {
						pool.ExpectQuery(`po.origin = 'auto_renewal' AND po.completed_at >= st.retired_at`).WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"blocked"}).AddRow(false))
					}
					pool.ExpectExec("UPDATE subscription_period").WithArgs(subID, repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					pool.ExpectExec("UPDATE subscription_period").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					pool.ExpectExec("UPDATE subscription").WithArgs(subID, planID, &methodID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					expectAuthorIncome(pool, repoTestOrderID, 15000)
				}
			}
			if tt.activationError {
				repoExpectRollback(pool)
			} else {
				expectWebhookProcessed(pool, event)
				repoExpectCommit(pool)
			}
			err := repo.ApplyPaymentWebhook(context.Background(), event)
			if tt.activationError {
				require.ErrorIs(t, err, repoTestDBErr)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestRepository_ApplyPaymentWebhook_AlreadyFailed(t *testing.T) {
	for _, status := range []string{"canceled"} {
		t.Run(status, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			event := repoWebhook(status)
			event.FailureReason = "canceled_by_user"
			order := repoWebhookOrder(models.StatusFailed, models.PurposeDonation)
			order.ProviderPaymentID = ptr(repoTestExternalID)
			if status == "canceled" {
				order.ProviderStatus = models.ProviderStatusCanceled
			} else {
				order.ProviderStatus = "not_found"
			}
			repoExpectBegin(pool)
			expectWebhookEvent(pool, event, false)
			expectWebhookOrder(pool, order)
			if status == "canceled" {
				pool.ExpectQuery("SELECT status, provider_status, failure_reason").WithArgs(repoTestOrderID).WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "reason"}).AddRow(models.StatusFailed, models.ProviderStatusCanceled, ptr(event.FailureReason)))
			}
			expectWebhookProcessed(pool, event)
			repoExpectCommit(pool)
			require.NoError(t, repo.ApplyPaymentWebhook(context.Background(), event))
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
