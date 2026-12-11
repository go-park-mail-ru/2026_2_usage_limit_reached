package repository

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

var (
	repoTestOrderID       = uuid.MustParse("10000000-0000-4000-8000-000000000001")
	repoTestSecondOrderID = uuid.MustParse("10000000-0000-4000-8000-000000000002")
	repoTestPayerID       = uuid.MustParse("30000000-0000-4000-8000-000000000001")
	repoTestAuthorID      = uuid.MustParse("30000000-0000-4000-8000-000000000002")
	repoTestTime          = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	repoTestDBErr         = errors.New("database connection lost")
	repoTestExternalID    = "external-transaction-1"
	repoTestFailureReason = "insufficient funds"
)

const repoTestProcessingTimeout = 10 * time.Minute

var repoTestOrderColumns = []string{
	"id", "payer_id", "request_key", "purpose", "origin", "expected_amount_minor", "currency", "status",
	"provider", "provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency",
	"failure_reason", "completed_at", "confirmation_url", "save_payment_method", "payment_method_id", "expires_at", "paid_at",
	"canceled_at", "created_at", "updated_at",
}

func newPaymentRepositoryTest(t *testing.T) (*MonetizationRepository, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &MonetizationRepository{pool: pool, logger: logger}, pool
}

func repoExpectBegin(pool pgxmock.PgxPoolIface) {
	pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
}

func repoExpectCommit(pool pgxmock.PgxPoolIface) {
	pool.ExpectCommit()
	pool.ExpectRollback()
}

func repoExpectRollback(pool pgxmock.PgxPoolIface) {
	pool.ExpectRollback().Times(2)
}

func repoExpectedOrder(req dto.CreateDonationWithPayment, expiresAt *time.Time) *models.PaymentOrder {
	return &models.PaymentOrder{
		ID:                  repoTestOrderID,
		PayerID:             req.DonorID,
		RequestKey:          req.RequestKey,
		Purpose:             models.PurposeDonation,
		Origin:              models.OriginManual,
		ExpectedAmountMinor: req.AmountMinor,
		Currency:            req.Currency,
		Status:              models.StatusPending,
		Provider:            req.Provider,
		ProviderStatus:      models.ProviderStatusCreated,
		PaymentMethodID:     req.PaymentMethodID,
		ExpiresAt:           expiresAt,
		CreatedAt:           repoTestTime,
		UpdatedAt:           repoTestTime,
	}
}

func repoOrderRow(id uuid.UUID, status models.PaymentOrderStatus) *pgxmock.Rows {
	return pgxmock.NewRows(repoTestOrderColumns).AddRow(
		id,
		repoTestPayerID,
		"request-key-"+id.String(),
		models.PurposeDonation,
		models.OriginManual,
		int64(15000),
		"RUB",
		status,
		models.PaymentProviderMock,
		nil,
		models.ProviderStatusCreated,
		nil,
		nil,
		nil,
		nil,
		nil,
		false,
		nil,
		nil,
		nil,
		nil,
		repoTestTime,
		repoTestTime,
	)
}

func repoOrderRowForRequest(req dto.CreateDonationWithPayment, expiresAt *time.Time) *pgxmock.Rows {
	return pgxmock.NewRows(repoTestOrderColumns).AddRow(
		repoTestOrderID,
		req.DonorID,
		req.RequestKey,
		models.PurposeDonation,
		models.OriginManual,
		req.AmountMinor,
		req.Currency,
		models.StatusPending,
		req.Provider,
		nil,
		models.ProviderStatusCreated,
		nil,
		nil,
		nil,
		nil,
		nil,
		false,
		req.PaymentMethodID,
		expiresAt,
		nil,
		nil,
		repoTestTime,
		repoTestTime,
	)
}

func TestMonetizationRepository_New(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := NewMonetizationRepository(&postgres.DBClient{}, logger)

	require.NotNil(t, repo)
	require.Same(t, logger, repo.logger)
}

func TestMonetizationRepository_CreateDonationWithPayment_Atomic(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	expiresAt := repoTestTime.Add(15 * time.Minute)
	message := "thank you"
	req := dto.CreateDonationWithPayment{
		DonorID:     repoTestPayerID,
		AuthorID:    repoTestAuthorID,
		RequestKey:  "atomic-donation-key",
		Message:     &message,
		IsAnonymous: true,
		AmountMinor: 15000,
		Currency:    "RUB",
		Provider:    models.PaymentProviderMock,
		ExpiresAt:   &expiresAt,
	}

	repoExpectBegin(pool)
	pool.ExpectQuery("INSERT INTO payment_order").WithArgs(
		req.DonorID, req.RequestKey, string(models.PurposeDonation), string(models.OriginManual),
		req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), false, req.ExpiresAt,
	).WillReturnRows(repoOrderRowForRequest(req, req.ExpiresAt))
	pool.ExpectQuery("INSERT INTO donation").WithArgs(
		repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous,
	).WillReturnRows(pgxmock.NewRows([]string{"created_at", "updated_at"}).AddRow(repoTestTime, repoTestTime))
	repoExpectCommit(pool)

	donation, order, err := repo.CreateDonationWithPayment(context.Background(), req)

	require.NoError(t, err)
	require.Equal(t, repoTestOrderID, donation.PaymentOrderID)
	require.Equal(t, req.DonorID, donation.DonorID)
	require.Equal(t, req.AuthorID, donation.AuthorID)
	require.Equal(t, req.Message, donation.Message)
	require.True(t, donation.IsAnonymous)
	require.Equal(t, repoTestTime, donation.CreatedAt)
	require.Equal(t, repoExpectedOrder(req, req.ExpiresAt), order)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CreateDonationWithPayment_RollsBackOnDonationFailure(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	req := dto.CreateDonationWithPayment{
		DonorID: repoTestPayerID, AuthorID: repoTestAuthorID, RequestKey: "atomic-donation-key",
		AmountMinor: 15000, Currency: "RUB", Provider: models.PaymentProviderMock,
	}
	repoExpectBegin(pool)
	pool.ExpectQuery("INSERT INTO payment_order").WithArgs(
		req.DonorID, req.RequestKey, string(models.PurposeDonation), string(models.OriginManual),
		req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), false, (*time.Time)(nil),
	).WillReturnRows(repoOrderRowForRequest(req, nil))
	pool.ExpectQuery("INSERT INTO donation").WithArgs(
		repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous,
	).WillReturnError(repoTestDBErr)
	repoExpectRollback(pool)

	donation, order, err := repo.CreateDonationWithPayment(context.Background(), req)

	require.Nil(t, donation)
	require.Nil(t, order)
	require.ErrorIs(t, err, repoTestDBErr)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CreateDonationWithPayment_IdempotentRetry(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	message := "thank you"
	req := dto.CreateDonationWithPayment{
		DonorID: repoTestPayerID, AuthorID: repoTestAuthorID, RequestKey: "retry-donation-key",
		Message: &message, AmountMinor: 15000, Currency: "RUB", Provider: models.PaymentProviderMock,
	}

	repoExpectBegin(pool)
	pool.ExpectQuery("INSERT INTO payment_order").WithArgs(
		req.DonorID, req.RequestKey, string(models.PurposeDonation), string(models.OriginManual),
		req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), false, (*time.Time)(nil),
	).WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("FROM payment_order").WithArgs(req.DonorID, req.RequestKey).
		WillReturnRows(repoOrderRowForRequest(req, nil))
	pool.ExpectQuery("INSERT INTO donation").WithArgs(
		repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous,
	).WillReturnError(pgx.ErrNoRows)
	pool.ExpectQuery("FROM donation").WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{
			"donor_id", "author_id", "message", "is_anonymous", "created_at", "updated_at",
		}).AddRow(req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, repoTestTime, repoTestTime))
	repoExpectCommit(pool)

	donation, order, err := repo.CreateDonationWithPayment(context.Background(), req)

	require.NoError(t, err)
	require.Equal(t, repoTestOrderID, donation.PaymentOrderID)
	require.Equal(t, req.Message, donation.Message)
	require.Equal(t, repoTestOrderID, order.ID)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_StartPayment(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	repoExpectBegin(pool)
	pool.ExpectQuery("FROM payment_order").WithArgs(repoTestOrderID).
		WillReturnRows(repoOrderRow(repoTestOrderID, models.StatusPending))
	pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	repoExpectCommit(pool)

	order, started, err := repo.StartPayment(context.Background(), repoTestOrderID)

	require.NoError(t, err)
	require.True(t, started)
	require.Equal(t, models.StatusProcessing, order.Status)
	require.Equal(t, models.PaymentProviderMock, order.Provider)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_GetOrdersByIDs(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	orderIDs := []uuid.UUID{repoTestOrderID, repoTestSecondOrderID, repoTestOrderID}
	expectedIDs := []uuid.UUID{repoTestOrderID, repoTestSecondOrderID}
	rows := pgxmock.NewRows(repoTestOrderColumns).
		AddRow(
			repoTestOrderID, repoTestPayerID, "request-one", models.PurposeDonation, models.OriginManual,
			int64(15000), "RUB", models.StatusPending, models.PaymentProviderMock, nil,
			models.ProviderStatusCreated, nil, nil, nil, nil, nil, false, nil, nil, nil, nil, repoTestTime, repoTestTime,
		).
		AddRow(
			repoTestSecondOrderID, repoTestPayerID, "request-two", models.PurposeDonation, models.OriginManual,
			int64(25000), "RUB", models.StatusProcessing, models.PaymentProviderMock, nil,
			models.ProviderStatusCreated, nil, nil, nil, nil, nil, false, nil, nil, nil, nil, repoTestTime, repoTestTime,
		)
	pool.ExpectQuery("WHERE id = ANY").WithArgs(expectedIDs).WillReturnRows(rows)

	got, err := repo.GetOrdersByIDs(context.Background(), orderIDs)

	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, models.StatusPending, got[repoTestOrderID].Status)
	require.Equal(t, int64(25000), got[repoTestSecondOrderID].ExpectedAmountMinor)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_GetOrderByID(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	pool.ExpectQuery("FROM payment_order WHERE id =").
		WithArgs(repoTestOrderID).
		WillReturnRows(repoOrderRow(repoTestOrderID, models.StatusPending))

	got, err := repo.GetOrderByID(context.Background(), repoTestOrderID)

	require.NoError(t, err)
	require.Equal(t, repoTestOrderID, got.ID)
	require.Equal(t, models.PaymentProviderMock, got.Provider)
	require.Equal(t, models.ProviderStatusCreated, got.ProviderStatus)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CompleteSuccessfulPayment(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	completedAt := repoTestTime.Add(time.Minute)
	pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	pool.ExpectQuery("SELECT\\s+status, purpose, payer_id, provider").
		WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{
			"status", "purpose", "payer_id", "provider", "expected_amount_minor", "currency",
			"provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency", "completed_at",
		}).AddRow(
			models.StatusProcessing, models.PurposeDonation, repoTestPayerID, models.PaymentProviderMock,
			int64(15000), "RUB", nil, models.ProviderStatusCreated, nil, nil, nil,
		))
	pool.ExpectExec("UPDATE payment_order").WithArgs(
		repoTestOrderID, repoTestExternalID, string(models.ProviderStatusSucceeded), int64(15000), "RUB", completedAt,
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec("UPDATE payment_order").WithArgs(
		repoTestOrderID, int64(15000), "RUB",
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	repoExpectCommit(pool)

	requireRefund, err := repo.CompleteSuccessfulPayment(context.Background(), dto.PaymentToComplete{
		OrderID:            repoTestOrderID,
		ProviderPaymentID:  repoTestExternalID,
		ChargedAmountMinor: 15000,
		ChargedCurrency:    "RUB",
		ProviderStatus:     string(models.ProviderStatusSucceeded),
		CompletedAt:        completedAt,
	})

	require.NoError(t, err)
	require.False(t, requireRefund)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_FailPayment(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	pool.ExpectQuery("SELECT status, provider_status, failure_reason").
		WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "failure_reason"}).
			AddRow(models.StatusProcessing, models.ProviderStatusCreated, nil))
	pool.ExpectExec("UPDATE payment_order").WithArgs(
		repoTestOrderID, string(models.ProviderStatusCanceled), repoTestFailureReason,
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	repoExpectCommit(pool)

	err := repo.FailPayment(
		context.Background(),
		repoTestOrderID,
		string(models.ProviderStatusCanceled),
		repoTestFailureReason,
	)

	require.NoError(t, err)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CancelExpiredOrders(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	repoExpectBegin(pool)
	pool.ExpectQuery("SELECT po.id FROM payment_order po").
		WithArgs(repoTestProcessingTimeout.Seconds(), 10).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(repoTestOrderID))
	pool.ExpectQuery("SELECT status, provider_status").
		WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status"}).
			AddRow(models.StatusPending, models.ProviderStatusCreated))
	pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	repoExpectCommit(pool)

	count, err := repo.CancelExpiredOrders(context.Background(), 10, repoTestProcessingTimeout)

	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_GetProcessingOrders(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	pool.ExpectQuery("FROM payment_order").WithArgs(10).
		WillReturnRows(pgxmock.NewRows([]string{"id", "provider", "provider_payment_id"}).
			AddRow(repoTestOrderID, models.PaymentProviderMock, repoTestExternalID))

	got, err := repo.GetProcessingOrders(context.Background(), 10)

	require.NoError(t, err)
	require.Equal(t, []dto.PaymentOrderToReconcile{{
		OrderID:           repoTestOrderID,
		Provider:          models.PaymentProviderMock,
		ProviderPaymentID: repoTestExternalID,
	}}, got)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestUniqueUUIDs(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		[]uuid.UUID{repoTestOrderID, repoTestSecondOrderID},
		uniqueUUIDs([]uuid.UUID{repoTestOrderID, repoTestSecondOrderID, repoTestOrderID}),
	)
	require.Empty(t, uniqueUUIDs(nil))
}

func TestMonetizationRepository_RecordPendingPayment(t *testing.T) {
	for _, tt := range []struct {
		name           string
		status         models.PaymentOrderStatus
		providerStatus models.PaymentProviderStatus
		externalID     *string
		conflict       bool
	}{
		{name: "save redirect", status: models.StatusProcessing, providerStatus: models.ProviderStatusCreated},
		{name: "repeat same payment", status: models.StatusProcessing, providerStatus: "pending", externalID: ptr(repoTestExternalID)},
		{name: "paid cannot be overwritten", status: models.StatusPaid, providerStatus: models.ProviderStatusSucceeded, externalID: ptr(repoTestExternalID), conflict: true},
		{name: "different external payment rejected", status: models.StatusProcessing, providerStatus: "pending", externalID: ptr("other-id"), conflict: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			repoExpectBegin(pool)
			pool.ExpectQuery("SELECT status, provider_status, provider_payment_id").WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "provider_payment_id"}).AddRow(tt.status, tt.providerStatus, tt.externalID))
			link := "https://example.test/confirm"
			if tt.conflict {
				repoExpectRollback(pool)
			} else {
				pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, repoTestExternalID, "pending", &link).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				repoExpectCommit(pool)
			}
			err := repo.RecordPendingPayment(context.Background(), repoTestOrderID, repoTestExternalID, "pending", &link)
			if tt.conflict {
				require.ErrorIs(t, err, models.ErrPaymentOperationConflict)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestMonetizationRepository_StartPayment_RetryUncertainCreation(t *testing.T) {
	repo, pool := newPaymentRepositoryTest(t)
	repoExpectBegin(pool)
	pool.ExpectQuery("FROM payment_order").WithArgs(repoTestOrderID).WillReturnRows(repoOrderRow(repoTestOrderID, models.StatusProcessing))
	repoExpectCommit(pool)
	order, started, err := repo.StartPayment(context.Background(), repoTestOrderID)
	require.NoError(t, err)
	require.True(t, started)
	require.Equal(t, models.StatusProcessing, order.Status)
	require.Nil(t, order.ProviderPaymentID)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CompleteSuccessfulPayment_AmountMismatch(t *testing.T) {
	for _, tt := range []struct {
		name     string
		amount   int64
		currency string
	}{
		{name: "amount mismatch", amount: 14999, currency: "RUB"},
		{name: "currency mismatch", amount: 15000, currency: "USD"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			repoExpectBegin(pool)
			pool.ExpectQuery("SELECT\\s+status, purpose, payer_id, provider").WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{
					"status", "purpose", "payer_id", "provider", "expected_amount_minor", "currency",
					"provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency", "completed_at",
				}).AddRow(models.StatusProcessing, models.PurposeDonation, repoTestPayerID, models.PaymentProviderMock, int64(15000), "RUB", nil, models.ProviderStatusCreated, nil, nil, nil))
			pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, repoTestExternalID, "succeeded", tt.amount, tt.currency, repoTestTime).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectExec("UPDATE payment_order SET status = 'failed'").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectExec("INSERT INTO refund").WithArgs(repoTestOrderID, reasonAmountMismatch).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			repoExpectCommit(pool)
			refund, err := repo.CompleteSuccessfulPayment(context.Background(), dto.PaymentToComplete{
				OrderID: repoTestOrderID, ProviderPaymentID: repoTestExternalID, ProviderStatus: "succeeded", ChargedAmountMinor: tt.amount, ChargedCurrency: tt.currency, CompletedAt: repoTestTime,
			})
			require.NoError(t, err)
			require.True(t, refund)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
