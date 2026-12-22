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
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

var (
	repoTestOrderID       = uuid.MustParse("10000000-0000-4000-8000-000000000001")
	repoTestSecondOrderID = uuid.MustParse("10000000-0000-4000-8000-000000000002")
	repoTestPayerID       = uuid.MustParse("30000000-0000-4000-8000-000000000001")
	repoTestAuthorID      = uuid.MustParse("30000000-0000-4000-8000-000000000002")
	repoTestTime          = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	errRepoTestDB         = errors.New("database connection lost")
	repoTestExternalID    = "external-transaction-1"
	repoTestFailureReason = "insufficient funds"
)

var repoTestOrderColumns = []string{
	"id", "payer_id", "request_key", "purpose", "origin", "expected_amount_minor", "currency", "status",
	"provider", "provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency",
	"failure_reason", "completed_at", "confirmation_url", "save_payment_method", "payment_method_id", "saved_payment_method_id", "expires_at", "paid_at",
	"canceled_at", "created_at", "updated_at",
}

func newPaymentRepositoryTest(t *testing.T) (*MonetizationRepository, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &MonetizationRepository{pool: pool, logger: logger, outbox: outbox.NewWriter(OutboxTable)}, pool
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
		SavePaymentMethod:   req.SavePaymentMethod,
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
		req.SavePaymentMethod,
		req.PaymentMethodID,
		nil,
		expiresAt,
		nil,
		nil,
		repoTestTime,
		repoTestTime,
	)
}

func TestMonetizationRepository_New(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := NewMonetizationRepository(&postgres.DBClient{}, logger, 0)

	require.NotNil(t, repo)
	require.Same(t, logger, repo.logger)
}

func TestMonetizationRepository_CreateDonationWithPayment_Atomic(t *testing.T) {
	t.Parallel()

	repo, pool := newPaymentRepositoryTest(t)
	expiresAt := repoTestTime.Add(15 * time.Minute)
	message := "thank you"
	postID := uuid.New()
	req := dto.CreateDonationWithPayment{
		PostID:            &postID,
		SavePaymentMethod: true,
		DonorID:           repoTestPayerID,
		AuthorID:          repoTestAuthorID,
		RequestKey:        "atomic-donation-key",
		Message:           &message,
		IsAnonymous:       true,
		AmountMinor:       15000,
		Currency:          "RUB",
		Provider:          models.PaymentProviderMock,
		ExpiresAt:         &expiresAt,
	}

	repoExpectBegin(pool)
	pool.ExpectQuery("INSERT INTO payment_order").WithArgs(
		req.DonorID, req.RequestKey, string(models.PurposeDonation), string(models.OriginManual),
		req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), req.SavePaymentMethod, req.ExpiresAt,
		0).WillReturnRows(repoOrderRowForRequest(req, req.ExpiresAt))
	pool.ExpectQuery("INSERT INTO donation .*post_id").WithArgs(
		repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, req.PostID,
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
		req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), req.SavePaymentMethod, (*time.Time)(nil),
		0).WillReturnRows(repoOrderRowForRequest(req, nil))
	pool.ExpectQuery("INSERT INTO donation .*post_id").WithArgs(
		repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, req.PostID,
	).WillReturnError(errRepoTestDB)
	repoExpectRollback(pool)

	donation, order, err := repo.CreateDonationWithPayment(context.Background(), req)

	require.Nil(t, donation)
	require.Nil(t, order)
	require.ErrorIs(t, err, errRepoTestDB)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestMonetizationRepository_CreateDonationWithPayment_IdempotentRetry(t *testing.T) {
	t.Parallel()

	postID, otherID := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name              string
		stored, requested *uuid.UUID
		conflict          bool
	}{
		{name: "profile"},
		{name: "same post", stored: &postID, requested: &postID},
		{name: "different post", stored: &postID, requested: &otherID, conflict: true},
		{name: "post omitted", stored: &postID, conflict: true},
		{name: "post added", requested: &postID, conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			message := "thank you"
			req := dto.CreateDonationWithPayment{
				DonorID: repoTestPayerID, AuthorID: repoTestAuthorID, RequestKey: "retry-donation-key",
				PostID: tc.requested, Message: &message, AmountMinor: 15000, Currency: "RUB", Provider: models.PaymentProviderMock,
			}

			repoExpectBegin(pool)
			pool.ExpectQuery("INSERT INTO payment_order").WithArgs(
				req.DonorID, req.RequestKey, string(models.PurposeDonation), string(models.OriginManual),
				req.AmountMinor, req.Currency, req.Provider, (*uuid.UUID)(nil), req.SavePaymentMethod, (*time.Time)(nil),
				0).WillReturnError(pgx.ErrNoRows)
			pool.ExpectQuery("FROM payment_order").WithArgs(req.DonorID, req.RequestKey).
				WillReturnRows(repoOrderRowForRequest(req, nil))
			pool.ExpectQuery("INSERT INTO donation .*post_id").WithArgs(
				repoTestOrderID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, req.PostID,
			).WillReturnError(pgx.ErrNoRows)
			pool.ExpectQuery("FROM donation").WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{
					"donor_id", "author_id", "message", "is_anonymous", "post_id", "created_at", "updated_at",
				}).AddRow(req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, tc.stored, repoTestTime, repoTestTime))
			if tc.conflict {
				repoExpectRollback(pool)
			} else {
				repoExpectCommit(pool)
			}

			donation, order, err := repo.CreateDonationWithPayment(context.Background(), req)

			if tc.conflict {
				require.ErrorIs(t, err, models.ErrIdempotencyKeyReused)
				require.NoError(t, pool.ExpectationsWereMet())
				return
			}
			require.NoError(t, err)
			require.Equal(t, repoTestOrderID, donation.PaymentOrderID)
			require.Equal(t, req.Message, donation.Message)
			require.Equal(t, repoTestOrderID, order.ID)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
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
			repoTestOrderID,
			repoTestPayerID,
			"request-one",
			models.PurposeDonation,
			models.OriginManual,
			int64(15000),
			"RUB",
			models.StatusPending,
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
			nil,
			repoTestTime,
			repoTestTime,
		).
		AddRow(
			repoTestSecondOrderID,
			repoTestPayerID,
			"request-two",
			models.PurposeDonation,
			models.OriginManual,
			int64(25000),
			"RUB",
			models.StatusProcessing,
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
			nil,
			repoTestTime,
			repoTestTime,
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
			"provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency", "completed_at", "save_payment_method", "payment_method_id", "saved_payment_method_id",
		}).AddRow(
			models.StatusProcessing,
			models.PurposeDonation,
			repoTestPayerID,
			models.PaymentProviderMock,
			int64(15000),
			"RUB",
			nil,
			models.ProviderStatusCreated,
			nil,
			nil,
			nil,
			false,
			nil,
			nil,
		))
	pool.ExpectExec("UPDATE payment_order").WithArgs(
		repoTestOrderID, repoTestExternalID, string(models.ProviderStatusSucceeded), int64(15000), "RUB", completedAt,
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec("UPDATE payment_order").WithArgs(
		repoTestOrderID, int64(15000), "RUB",
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectAuthorIncome(pool, repoTestOrderID, 15000)
	expectDonationNotification(pool)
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

func TestFailPaymentDisablesRejectedMethod(t *testing.T) {
	for _, tt := range []struct {
		reason     string
		disable    bool
		writeError bool
	}{
		{reason: "permission_revoked", disable: true},
		{reason: "card_expired", disable: true},
		{reason: "payment_method_restricted", disable: true},
		{reason: "insufficient_funds"},
		{reason: "issuer_unavailable"},
		{reason: "payment_method_limit_exceeded"},
		{reason: "general_decline"},
		{reason: "unknown_reason"},
		{reason: "permission_revoked", disable: true, writeError: true},
	} {
		t.Run(tt.reason, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			pool.ExpectBegin()
			pool.ExpectQuery("SELECT status, provider_status, failure_reason").
				WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status", "failure_reason"}).
					AddRow("processing", "pending", nil))
			pool.ExpectExec("UPDATE payment_order SET status = 'failed'").
				WithArgs(repoTestOrderID, paymentprovider.StatusCanceled, tt.reason).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			if tt.disable {
				call := pool.ExpectExec("UPDATE payment_method pm").
					WithArgs(repoTestOrderID)
				if tt.writeError {
					call.WillReturnError(errRepoTestDB)
				} else {
					call.WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				}
			}
			if tt.writeError {
				pool.ExpectRollback()
				pool.ExpectRollback()
			} else {
				pool.ExpectCommit()
				pool.ExpectRollback()
			}
			err := pgx.BeginTxFunc(context.Background(), pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
				return repo.failPayment(context.Background(), tx, repoTestOrderID, paymentprovider.StatusCanceled, tt.reason)
			})
			if tt.writeError {
				require.ErrorIs(t, err, errRepoTestDB)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestMonetizationRepository_CancelExpiredOrders(t *testing.T) {
	for _, tt := range []struct {
		name         string
		purpose      models.PaymentOrderPurpose
		cleanupError bool
	}{
		{name: "donation", purpose: models.PurposeDonation},
		{name: "subscription", purpose: models.PurposeSubscriptionPeriod},
		{name: "subscription cleanup rolls back cancellation", purpose: models.PurposeSubscriptionPeriod, cleanupError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {

			repo, pool := newPaymentRepositoryTest(t)
			repoExpectBegin(pool)
			pool.ExpectQuery(`SELECT po.id, po.purpose FROM payment_order po.*po.status = 'pending'.*po.expires_at <= now\(\).*FOR UPDATE OF po SKIP LOCKED`).
				WithArgs(10).
				WillReturnRows(pgxmock.NewRows([]string{"id", "purpose"}).AddRow(repoTestOrderID, tt.purpose))
			pool.ExpectQuery("SELECT status, provider_status").
				WithArgs(repoTestOrderID).
				WillReturnRows(pgxmock.NewRows([]string{"status", "provider_status"}).
					AddRow(models.StatusPending, models.ProviderStatusCreated))
			pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			if tt.purpose == models.PurposeSubscriptionPeriod {
				subID := uuid.New()
				pool.ExpectQuery("SELECT s.id, s.status").WithArgs(repoTestOrderID).
					WillReturnRows(pgxmock.NewRows([]string{"id", "status"}).AddRow(subID, models.SubscriptionStatusPending))
				call := pool.ExpectExec("UPDATE subscription_period SET revoked_at").WithArgs(repoTestOrderID)
				if tt.cleanupError {
					call.WillReturnError(errRepoTestDB)
				} else {
					call.WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					pool.ExpectExec("UPDATE subscription SET status = 'canceled'").WithArgs(subID).
						WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				}
			}
			if tt.cleanupError {
				repoExpectRollback(pool)
			} else {
				repoExpectCommit(pool)
			}

			count, err := repo.CancelExpiredOrders(context.Background(), 10)

			if tt.cleanupError {
				require.ErrorIs(t, err, errRepoTestDB)
				require.Zero(t, count)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, count)
			}
			require.NoError(t, pool.ExpectationsWereMet())

		})
	}
}

const reconciliationClaimQuery = `WITH candidates AS.*po.reconcile_after <= now\(\).*po.status = 'processing'.*po.updated_at < now\(\) - interval '1 minute'.*po.status = 'paid'.*sp.activation_processed_at IS NULL.*NOT EXISTS \(SELECT 1 FROM refund.*ORDER BY po.reconcile_after, po.id LIMIT \$1 FOR UPDATE OF po SKIP LOCKED.*UPDATE payment_order po SET reconcile_after = now\(\) \+ interval '1 minute'.*RETURNING po.id, po.provider, COALESCE\(po.provider_payment_id, ''\)`

func TestMonetizationRepository_GetProcessingOrders(t *testing.T) {
	for _, tt := range []struct {
		name                                                string
		unknown, dbError, scanError, rowError, invalidLimit bool
	}{
		{name: "claims a batch before leaving the database"},
		{name: "unknown external ID is eligible", unknown: true},
		{name: "database failure", dbError: true},
		{name: "malformed row", scanError: true},
		{name: "iteration failure", rowError: true},
		{name: "nonpositive limit is rejected", invalidLimit: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			limit, externalID := 10, repoTestExternalID
			if tt.unknown {
				externalID = ""
			}
			if tt.invalidLimit {
				limit = 0
			} else {
				query := pool.ExpectQuery(reconciliationClaimQuery).WithArgs(limit)
				if tt.dbError {
					query.WillReturnError(errRepoTestDB)
				} else {
					rows := pgxmock.NewRows([]string{"id", "provider", "provider_payment_id"})
					if tt.scanError {
						rows.AddRow("invalid-uuid", "yookassa", externalID)
					} else {
						rows.AddRow(repoTestOrderID, "yookassa", externalID)
					}
					if tt.rowError {
						rows.RowError(0, errRepoTestDB)
					}
					query.WillReturnRows(rows)
				}
			}
			got, err := repo.GetProcessingOrders(context.Background(), limit)
			if tt.dbError || tt.scanError || tt.rowError || tt.invalidLimit {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, []dto.PaymentOrderToReconcile{{OrderID: repoTestOrderID, Provider: "yookassa", ProviderPaymentID: externalID}}, got)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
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
					"provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency", "completed_at", "save_payment_method", "payment_method_id", "saved_payment_method_id",
				}).AddRow(
					models.StatusProcessing,
					models.PurposeDonation,
					repoTestPayerID,
					models.PaymentProviderMock,
					int64(15000),
					"RUB",
					nil,
					models.ProviderStatusCreated,
					nil,
					nil,
					nil,
					false,
					nil,
					nil,
				))
			pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, repoTestExternalID, "succeeded", tt.amount, tt.currency, repoTestTime).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectExec("UPDATE payment_order SET status = 'failed'").WithArgs(repoTestOrderID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			pool.ExpectExec("INSERT INTO refund").WithArgs(repoTestOrderID, reasonAmountMismatch).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			expectNoAuthorRefund(pool, repoTestOrderID)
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

func repoPaymentLockRow(order *models.PaymentOrder) *pgxmock.Rows {
	return pgxmock.NewRows([]string{
		"status", "purpose", "payer_id", "provider", "expected_amount_minor", "currency",
		"provider_payment_id", "provider_status", "charged_amount_minor", "charged_currency", "completed_at",
		"save_payment_method", "payment_method_id", "saved_payment_method_id",
	}).AddRow(order.Status, order.Purpose, order.PayerID, order.Provider, order.ExpectedAmountMinor, order.Currency,
		order.ProviderPaymentID, order.ProviderStatus, order.ChargedAmountMinor, order.ChargedCurrency, order.CompletedAt,
		order.SavePaymentMethod, order.PaymentMethodID, order.SavedPaymentMethodID)
}

var repoMethodColumns = []string{"id", "user_id", "provider", "provider_method_id", "method_type", "disabled_at", "created_at", "updated_at"}

func repoMethodRow(id, userID uuid.UUID, info dto.PaymentMethodInfo) *pgxmock.Rows {
	return pgxmock.NewRows(repoMethodColumns).AddRow(id, userID, models.PaymentProviderMock, info.ProviderMethodID, info.MethodType,
		nil, repoTestTime, repoTestTime)
}

func TestMonetizationRepository_CompleteSuccessfulPayment_SavedMethod(t *testing.T) {
	for _, tt := range []struct {
		name       string
		purpose    models.PaymentOrderPurpose
		consent    bool
		saved      bool
		selected   bool
		duplicate  bool
		invalid    bool
		otherOwner bool
		wantSave   bool
		checkError bool
	}{
		{name: "save after donation", purpose: models.PurposeDonation, consent: true, saved: true, wantSave: true},
		{name: "method constraint failure preserves payment", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, wantSave: true, checkError: true},
		{name: "save after subscription", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, wantSave: true},
		{name: "provider saved without user consent", purpose: models.PurposeSubscriptionPeriod, saved: true},
		{name: "provider refused to save", purpose: models.PurposeSubscriptionPeriod, consent: true},
		{name: "repeat successful notification", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, duplicate: true},
		{name: "selected card cannot be replaced", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, selected: true},
		{name: "empty provider method rejected", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, invalid: true},
		{name: "saved token belongs to another user", purpose: models.PurposeSubscriptionPeriod, consent: true, saved: true, otherOwner: true, wantSave: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			localID := uuid.New()
			info := dto.PaymentMethodInfo{Saved: tt.saved, ProviderMethodID: "saved-provider-method", MethodType: "bank_card"}
			if tt.invalid {
				info.ProviderMethodID = ""
			}
			order := &models.PaymentOrder{ID: repoTestOrderID, PayerID: repoTestPayerID, Purpose: tt.purpose, Provider: models.PaymentProviderMock, Status: models.StatusProcessing, ProviderStatus: models.ProviderStatusCreated, ExpectedAmountMinor: 15000, Currency: "RUB", SavePaymentMethod: tt.consent}
			if tt.selected {
				order.PaymentMethodID = &localID
			}
			if tt.duplicate {
				order.Status = models.StatusPaid
				order.ProviderStatus = models.ProviderStatusSucceeded
				order.ProviderPaymentID = ptr(repoTestExternalID)
				order.ChargedAmountMinor = ptr(int64(15000))
				order.ChargedCurrency = ptr("RUB")
				order.CompletedAt = ptr(repoTestTime)
				order.SavedPaymentMethodID = &localID
			}
			repoExpectBegin(pool)
			pool.ExpectQuery("SELECT\\s+status, purpose, payer_id, provider").WithArgs(repoTestOrderID).WillReturnRows(repoPaymentLockRow(order))
			if !tt.duplicate {
				pool.ExpectExec("UPDATE payment_order").WithArgs(repoTestOrderID, repoTestExternalID, "succeeded", int64(15000), "RUB", repoTestTime).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}
			if tt.wantSave || tt.invalid {
				pool.ExpectBegin()
			}
			if tt.wantSave {
				expectation := pool.ExpectQuery(`INSERT INTO payment_method.*ON CONFLICT \(provider, provider_method_id\).*WHERE payment_method.user_id = EXCLUDED.user_id`).WithArgs(repoTestPayerID, models.PaymentProviderMock, info.ProviderMethodID, info.MethodType)
				if tt.checkError {
					expectation.WillReturnError(&pgconn.PgError{Code: "23514"})
				} else if tt.otherOwner {
					expectation.WillReturnError(pgx.ErrNoRows)
				} else {
					expectation.WillReturnRows(repoMethodRow(localID, repoTestPayerID, info))
					pool.ExpectExec("UPDATE payment_order SET saved_payment_method_id").WithArgs(repoTestOrderID, localID).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				}
			}
			if tt.invalid || tt.otherOwner || tt.checkError {
				pool.ExpectRollback()
			} else if tt.wantSave {
				pool.ExpectCommit()
			}
			if !tt.duplicate {
				pool.ExpectExec("UPDATE payment_order SET status = 'paid'").WithArgs(repoTestOrderID, int64(15000), "RUB").WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}
			if tt.purpose == models.PurposeDonation {
				expectAuthorIncome(pool, repoTestOrderID, 15000)
				if !tt.duplicate {
					expectDonationNotification(pool)
				}
			}
			repoExpectCommit(pool)
			refund, err := repo.CompleteSuccessfulPayment(context.Background(), dto.PaymentToComplete{OrderID: repoTestOrderID, ProviderPaymentID: repoTestExternalID, ProviderStatus: "succeeded", ChargedAmountMinor: 15000, ChargedCurrency: "RUB", CompletedAt: repoTestTime, PaymentMethod: &info})
			require.NoError(t, err)
			require.False(t, refund)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestMonetizationRepository_DonationRetryAfterSavingMethod(t *testing.T) {
	req := dto.CreateDonationWithPayment{DonorID: repoTestPayerID, AmountMinor: 15000, Currency: "RUB", Provider: models.PaymentProviderMock, SavePaymentMethod: true}
	order := repoExpectedOrder(req, nil)
	order.SavedPaymentMethodID = ptr(uuid.New())
	require.NoError(t, validateExistingDonationOrder(order, req))
	req.SavePaymentMethod = false
	require.ErrorIs(t, validateExistingDonationOrder(order, req), models.ErrIdempotencyKeyReused)
}

func expectDonationNotification(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery("SELECT author_id, is_anonymous, statement_timestamp").WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{"author_id", "is_anonymous", "occurred_at"}).AddRow(repoTestAuthorID, false, repoTestTime))
	pool.ExpectExec("INSERT INTO \"monetization_event_outbox\"").WithArgs(pgxmock.AnyArg(), "donation_received", repoTestTime.UTC(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

func expectSubscriberNotificationFact(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery("INSERT INTO subscriber_notification_fact").WithArgs(repoTestOrderID).
		WillReturnRows(pgxmock.NewRows([]string{"reader_id", "author_id", "activation_processed_at"}))
}
