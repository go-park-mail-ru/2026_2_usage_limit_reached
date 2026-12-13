package repository

import (
	"context"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func repoRenewalOrderRow(id uuid.UUID, requestKey string, methodID *uuid.UUID, status models.PaymentOrderStatus) *pgxmock.Rows {
	return pgxmock.NewRows(repoTestOrderColumns).AddRow(id, repoTestPayerID, requestKey, models.PurposeSubscriptionPeriod, models.OriginAutoRenewal,
		int64(15000), "RUB", status, models.PaymentProviderMock, nil, models.ProviderStatusCreated, nil, nil, nil, nil, nil, false, methodID, nil, nil, nil, nil, repoTestTime, repoTestTime)
}

const dueRenewalQuery = `WHERE s.status = 'active' AND s.cancellation_requested_at IS NULL AND s.payment_method_id IS NOT NULL.*st.retired_at IS NULL.*ORDER BY previous.period_end, s.id LIMIT \$3 FOR UPDATE OF s SKIP LOCKED`
const renewalTermsQuery = `JOIN payment_method pm ON pm.id = s.payment_method_id AND pm.user_id = s.user_id AND pm.provider = \$2 AND pm.disabled_at IS NULL.*bp.interval_unit = 'day' AND bp.interval_count = 30 AND bp.currency = 'RUB' AND st.retired_at IS NULL`
const renewalExistingQuery = `SELECT id, status FROM payment_order WHERE payer_id = \$1 AND request_key = \$2`
const renewalPendingQuery = `WHERE sp.subscription_id = \$1 AND po.request_key <> \$2 AND po.status IN \('pending', 'processing'\)`

func dueRenewalRows(subscriptionID, previousID uuid.UUID) *pgxmock.Rows {
	return pgxmock.NewRows([]string{"subscription_id", "previous_id", "period_end"}).AddRow(subscriptionID, previousID, repoTestTime)
}

func renewalTermsRows(planID, methodID uuid.UUID) *pgxmock.Rows {
	return pgxmock.NewRows([]string{"user_id", "plan_id", "method_id", "amount", "currency", "author_id"}).AddRow(repoTestPayerID, planID, methodID, int64(15000), "RUB", repoTestAuthorID)
}

func expectRenewalCreation(pool pgxmock.PgxPoolIface, orderID, subscriptionID, previousID, planID, methodID uuid.UUID) {
	key := "renewal:" + subscriptionID.String() + ":" + previousID.String()
	pool.ExpectQuery("INSERT INTO payment_order").WithArgs(repoTestPayerID, key, string(models.PurposeSubscriptionPeriod), string(models.OriginAutoRenewal), int64(15000), "RUB", models.PaymentProviderMock, &methodID, false, (*time.Time)(nil), 0).
		WillReturnRows(repoRenewalOrderRow(orderID, key, &methodID, models.StatusPending))
	pool.ExpectQuery("SELECT EXISTS").WithArgs(methodID, repoTestPayerID, models.PaymentProviderMock).WillReturnRows(pgxmock.NewRows([]string{"usable"}).AddRow(true))
	pool.ExpectExec(`INSERT INTO subscription_period.*GREATEST`).WithArgs(orderID, subscriptionID, planID, repoTestTime).WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

func TestMonetizationRepository_CreateSubscriptionRenewalOrders(t *testing.T) {
	for _, tt := range []struct {
		name     string
		existing bool
		paid     bool
		empty    bool
		dbError  bool
	}{
		{name: "new period uses subscription method"},
		{name: "repeat pending order", existing: true},
		{name: "paid order awaits activation", paid: true},
		{name: "no eligible subscriptions", empty: true},
		{name: "selection failure rolls back", dbError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			subscriptionID, planID, methodID, previousID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			key := "renewal:" + subscriptionID.String() + ":" + previousID.String()
			repoExpectBegin(pool)
			paid := pgxmock.NewRows([]string{"order_id", "subscription_id", "author_id"})
			if tt.paid {
				paid.AddRow(repoTestOrderID, subscriptionID, repoTestAuthorID)
			}
			paidQuery := pool.ExpectQuery(`po.origin = 'auto_renewal'.*sp.activation_processed_at IS NULL`).WithArgs(models.PaymentProviderMock, 1)
			if tt.dbError {
				paidQuery.WillReturnError(repoTestDBErr)
				repoExpectRollback(pool)
			} else {
				paidQuery.WillReturnRows(paid)
				if !tt.paid {
					rows := pgxmock.NewRows([]string{"subscription_id", "previous_id", "period_end"})
					if !tt.empty {
						rows = dueRenewalRows(subscriptionID, previousID)
					}
					pool.ExpectQuery(dueRenewalQuery).WithArgs((*time.Time)(nil), uuid.Nil, 1).WillReturnRows(rows)
					if !tt.empty {
						pool.ExpectQuery(renewalTermsQuery).WithArgs(subscriptionID, models.PaymentProviderMock).WillReturnRows(renewalTermsRows(planID, methodID))
						existing := pool.ExpectQuery(renewalExistingQuery).WithArgs(repoTestPayerID, key)
						if tt.existing {
							existing.WillReturnRows(pgxmock.NewRows([]string{"id", "status"}).AddRow(repoTestOrderID, models.StatusProcessing))
						} else {
							existing.WillReturnError(pgx.ErrNoRows)
						}
						pool.ExpectQuery(renewalPendingQuery).WithArgs(subscriptionID, key).WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
						if !tt.existing {
							expectRenewalCreation(pool, repoTestOrderID, subscriptionID, previousID, planID, methodID)
						}
					}
				}
				repoExpectCommit(pool)
			}
			renewals, err := repo.CreateSubscriptionRenewalOrders(context.Background(), models.PaymentProviderMock, 1)
			if tt.dbError {
				require.ErrorIs(t, err, repoTestDBErr)
			} else {
				require.NoError(t, err)
				if tt.empty {
					require.Empty(t, renewals)
				} else {
					require.Len(t, renewals, 1)
					require.Equal(t, repoTestOrderID, renewals[0].OrderID)
					require.Equal(t, subscriptionID, renewals[0].SubscriptionID)
					require.Equal(t, tt.paid, renewals[0].Paid)
				}
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestMonetizationRepository_CreateSubscriptionRenewalOrders_SkipsIneligible(t *testing.T) {
	for _, tt := range []struct {
		name          string
		status        models.PaymentOrderStatus
		pending       bool
		missingMethod bool
		archived      bool
	}{
		{name: "failed renewal is not charged again", status: models.StatusFailed},
		{name: "canceled renewal is not charged again", status: models.StatusCanceled},
		{name: "paid renewal waits for activation", status: models.StatusPaid},
		{name: "another pending purchase prevents renewal", pending: true},
		{name: "disabled or foreign-provider method is skipped", missingMethod: true},
		{name: "archived tier is skipped before creating an order", archived: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			subscriptionID, previousID, planID, methodID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			key := "renewal:" + subscriptionID.String() + ":" + previousID.String()
			repoExpectBegin(pool)
			pool.ExpectQuery(`sp.activation_processed_at IS NULL`).WithArgs(models.PaymentProviderMock, 1).WillReturnRows(pgxmock.NewRows([]string{"order_id", "subscription_id", "author_id"}))
			pool.ExpectQuery(dueRenewalQuery).WithArgs((*time.Time)(nil), uuid.Nil, 1).WillReturnRows(dueRenewalRows(subscriptionID, previousID))
			terms := pool.ExpectQuery(renewalTermsQuery).WithArgs(subscriptionID, models.PaymentProviderMock)
			if tt.missingMethod || tt.archived {
				terms.WillReturnError(pgx.ErrNoRows)
			} else {
				terms.WillReturnRows(renewalTermsRows(planID, methodID))
				existing := pool.ExpectQuery(renewalExistingQuery).WithArgs(repoTestPayerID, key)
				if tt.status != "" {
					existing.WillReturnRows(pgxmock.NewRows([]string{"id", "status"}).AddRow(repoTestOrderID, tt.status))
				} else {
					existing.WillReturnError(pgx.ErrNoRows)
					pool.ExpectQuery(renewalPendingQuery).WithArgs(subscriptionID, key).WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tt.pending))
				}
			}
			pool.ExpectQuery(dueRenewalQuery).WithArgs(&repoTestTime, subscriptionID, 1).WillReturnRows(pgxmock.NewRows([]string{"subscription_id", "previous_id", "period_end"}))
			repoExpectCommit(pool)
			renewals, err := repo.CreateSubscriptionRenewalOrders(context.Background(), models.PaymentProviderMock, 1)
			require.NoError(t, err)
			require.Empty(t, renewals)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestMonetizationRepository_CreateSubscriptionRenewalOrders_FillsBatchAfterSkippedPeriod(t *testing.T) {
	repo, pool := newPaymentRepositoryTest(t)
	firstID, secondID, firstPrevious, secondPrevious, planID, methodID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if firstID.String() > secondID.String() {
		firstID, secondID = secondID, firstID
	}
	firstKey := "renewal:" + firstID.String() + ":" + firstPrevious.String()
	secondKey := "renewal:" + secondID.String() + ":" + secondPrevious.String()
	repoExpectBegin(pool)
	pool.ExpectQuery(`sp.activation_processed_at IS NULL`).WithArgs(models.PaymentProviderMock, 1).WillReturnRows(pgxmock.NewRows([]string{"order_id", "subscription_id", "author_id"}))
	pool.ExpectQuery(dueRenewalQuery).WithArgs((*time.Time)(nil), uuid.Nil, 1).WillReturnRows(dueRenewalRows(firstID, firstPrevious))
	pool.ExpectQuery(renewalTermsQuery).WithArgs(firstID, models.PaymentProviderMock).WillReturnRows(renewalTermsRows(planID, methodID))
	pool.ExpectQuery(renewalExistingQuery).WithArgs(repoTestPayerID, firstKey).WillReturnRows(pgxmock.NewRows([]string{"id", "status"}).AddRow(repoTestOrderID, models.StatusFailed))
	pool.ExpectQuery(dueRenewalQuery).WithArgs(&repoTestTime, firstID, 1).WillReturnRows(dueRenewalRows(secondID, secondPrevious))
	pool.ExpectQuery(renewalTermsQuery).WithArgs(secondID, models.PaymentProviderMock).WillReturnRows(renewalTermsRows(planID, methodID))
	pool.ExpectQuery(renewalExistingQuery).WithArgs(repoTestPayerID, secondKey).WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery(renewalPendingQuery).WithArgs(secondID, secondKey).WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
	expectRenewalCreation(pool, repoTestSecondOrderID, secondID, secondPrevious, planID, methodID)
	repoExpectCommit(pool)
	renewals, err := repo.CreateSubscriptionRenewalOrders(context.Background(), models.PaymentProviderMock, 1)
	require.NoError(t, err)
	require.Len(t, renewals, 1)
	require.Equal(t, repoTestSecondOrderID, renewals[0].OrderID)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CreateSubscriptionRenewalOrders_TermsFailureRollsBack(t *testing.T) {
	repo, pool := newPaymentRepositoryTest(t)
	subscriptionID, previousID := uuid.New(), uuid.New()
	repoExpectBegin(pool)
	pool.ExpectQuery(`sp.activation_processed_at IS NULL`).WithArgs(models.PaymentProviderMock, 1).WillReturnRows(pgxmock.NewRows([]string{"order_id", "subscription_id", "author_id"}))
	pool.ExpectQuery(dueRenewalQuery).WithArgs((*time.Time)(nil), uuid.Nil, 1).WillReturnRows(dueRenewalRows(subscriptionID, previousID))
	pool.ExpectQuery(renewalTermsQuery).WithArgs(subscriptionID, models.PaymentProviderMock).WillReturnError(repoTestDBErr)
	repoExpectRollback(pool)
	renewals, err := repo.CreateSubscriptionRenewalOrders(context.Background(), models.PaymentProviderMock, 1)
	require.ErrorIs(t, err, repoTestDBErr)
	require.Nil(t, renewals)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_StartPayment_ValidatesRenewal(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancellation or archived tier prevents charge", true: "active subscription can charge"}[active], func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			methodID := uuid.New()
			repoExpectBegin(pool)
			pool.ExpectQuery("FROM payment_order").WithArgs(repoTestOrderID).WillReturnRows(repoRenewalOrderRow(repoTestOrderID, "renewal", &methodID, models.StatusPending))
			pool.ExpectQuery("SELECT EXISTS").WithArgs(methodID, repoTestPayerID, models.PaymentProviderMock).WillReturnRows(pgxmock.NewRows([]string{"usable"}).AddRow(true))
			pool.ExpectQuery(`s.status = 'active' AND s.cancellation_requested_at IS NULL.*st.retired_at IS NULL`).WithArgs(repoTestOrderID, repoTestPayerID).WillReturnRows(pgxmock.NewRows([]string{"active"}).AddRow(active))
			if active {
				pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				repoExpectCommit(pool)
			} else {
				repoExpectRollback(pool)
			}
			order, started, err := repo.StartPayment(context.Background(), repoTestOrderID)
			if active {
				require.NoError(t, err)
				require.NotNil(t, order)
				require.True(t, started)
			} else {
				require.ErrorIs(t, err, models.ErrSubscriptionChanged)
				require.False(t, started)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
