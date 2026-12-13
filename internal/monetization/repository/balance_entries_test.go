package repository

import (
	"context"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func expectNoAuthorRefund(pool pgxmock.PgxPoolIface, orderID uuid.UUID) {
	pool.ExpectQuery(`SELECT r.id, r.status, e.author_id, e.amount_minor FROM refund r`).WithArgs(orderID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "status", "author_id", "amount_minor"}))
}

func expectAuthorIncome(pool pgxmock.PgxPoolIface, orderID uuid.UUID, net int64) {
	pool.ExpectQuery(`SELECT COALESCE\(d.author_id, st.author_id\), po.author_amount_minor`).WithArgs(orderID).
		WillReturnRows(pgxmock.NewRows([]string{"author_id", "net"}).AddRow(repoTestAuthorID, net))
	pool.ExpectQuery(`SELECT id FROM author WHERE id = \$1 FOR UPDATE`).WithArgs(repoTestAuthorID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(repoTestAuthorID))
	pool.ExpectExec(`INSERT INTO author_balance_entry.*'income'.*ON CONFLICT`).WithArgs(repoTestAuthorID, orderID, net).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	expectNoAuthorRefund(pool, orderID)
}

func TestAuthorRefundBalanceAdjustment(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		available, debit, covered int64
	}{
		{name: "available income covers refund", available: 20000, debit: 14550},
		{name: "platform covers missing funds", available: 4550, debit: 4550, covered: 10000},
		{name: "all funds withdrawn or reserved", covered: 14550},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			refundID := uuid.New()
			repoExpectBegin(pool)
			pool.ExpectQuery(`SELECT r.id, r.status, e.author_id, e.amount_minor FROM refund r`).WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{"id", "status", "author", "net"}).
					AddRow(refundID, models.RefundPending, repoTestAuthorID, int64(14550)))
			pool.ExpectQuery(`SELECT id FROM author WHERE id = \$1 FOR UPDATE`).WithArgs(repoTestAuthorID).
				WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(repoTestAuthorID))
			pool.ExpectQuery(`SELECT EXISTS \(\s*SELECT 1 FROM author_balance_entry`).WithArgs(refundID).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
			pool.ExpectQuery(`WITH entries AS`).WithArgs(repoTestAuthorID).
				WillReturnRows(pgxmock.NewRows([]string{"available", "withdrawn", "currency"}).AddRow(tt.available, int64(0), "RUB"))
			pool.ExpectExec(`INSERT INTO author_balance_entry.*'refund'`).
				WithArgs(
					repoTestAuthorID,
					repoTestOrderID,
					refundID,
					-tt.debit,
					tt.covered,
				).
				WillReturnResult(pgxmock.NewResult("INSERT", 1))
			repoExpectCommit(pool)
			err := pgx.BeginTxFunc(context.Background(), repo.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
				return adjustAuthorRefund(context.Background(), tx, repoTestOrderID)
			})
			require.NoError(t, err)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestSuccessfulPaymentRollsBackWhenIncomeCannotBeCredited(t *testing.T) {
	repo, pool := newPaymentRepositoryTest(t)
	order := repoWebhookOrder(models.StatusProcessing, models.PurposeDonation)
	repoExpectBegin(pool)
	pool.ExpectQuery(`SELECT\s+status, purpose, payer_id, provider`).WithArgs(repoTestOrderID).
		WillReturnRows(repoPaymentLockRow(order))
	pool.ExpectExec(`UPDATE payment_order`).
		WithArgs(
			repoTestOrderID,
			repoTestExternalID,
			"succeeded",
			int64(15000),
			"RUB",
			repoTestTime,
		).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec(`UPDATE payment_order SET status = 'paid'`).WithArgs(repoTestOrderID, int64(15000), "RUB").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectQuery(`SELECT COALESCE\(d.author_id, st.author_id\), po.author_amount_minor`).WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{"author", "net"}).AddRow(repoTestAuthorID, int64(14550)))
	pool.ExpectQuery(`SELECT id FROM author WHERE id = \$1 FOR UPDATE`).WithArgs(repoTestAuthorID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(repoTestAuthorID))
	pool.ExpectExec(`INSERT INTO author_balance_entry`).WithArgs(repoTestAuthorID, repoTestOrderID, int64(14550)).
		WillReturnError(repoTestDBErr)
	repoExpectRollback(pool)
	_, err := repo.CompleteSuccessfulPayment(context.Background(), dto.PaymentToComplete{
		OrderID:            repoTestOrderID,
		ProviderPaymentID:  repoTestExternalID,
		ProviderStatus:     "succeeded",
		ChargedAmountMinor: 15000,
		ChargedCurrency:    "RUB",
		CompletedAt:        repoTestTime,
	})
	require.ErrorIs(t, err, repoTestDBErr)
	require.NoError(t, pool.ExpectationsWereMet())
}
