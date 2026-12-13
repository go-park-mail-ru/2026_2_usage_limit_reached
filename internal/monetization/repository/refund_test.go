package repository

import (
	"context"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

type refundCompletionArgument struct{ present bool }

func (a refundCompletionArgument) Match(value any) bool {
	timestamp, ok := value.(*time.Time)
	if !ok {
		return false
	}
	if !a.present {
		return timestamp == nil
	}
	return timestamp != nil && !timestamp.IsZero() && time.Since(*timestamp) < time.Minute
}

func TestRepository_ClaimRefunds(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "claim persists first start before network request", true: "database error"}[fail], func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			id, started := uuid.New(), repoTestTime
			query := pool.ExpectQuery(`WITH candidates AS.*r.status IN \('pending', 'processing'\).*po.provider = \$1.*FOR UPDATE OF r SKIP LOCKED.*UPDATE refund r.*processing_started_at = COALESCE\(r.processing_started_at, now\(\)\).*reconcile_after = now\(\) \+ interval '1 minute'.*FROM claimed r`).WithArgs("yookassa", 10)
			if fail {
				query.WillReturnError(repoTestDBErr)
			} else {
				query.WillReturnRows(pgxmock.NewRows([]string{"id", "order_id", "provider", "payment_id", "external_id", "amount", "currency", "reason", "status", "provider_status", "started_at"}).AddRow(id, repoTestOrderID, "yookassa", repoTestExternalID, nil, int64(15000), "RUB", "author_unavailable", models.RefundProcessing, "created", &started))
			}
			refunds, err := repo.ClaimRefunds(context.Background(), "yookassa", 10)
			if fail {
				require.ErrorIs(t, err, repoTestDBErr)
			} else {
				require.NoError(t, err)
				require.Len(t, refunds, 1)
				require.Equal(t, id, refunds[0].ID)
				require.Equal(t, &started, refunds[0].ProcessingStartedAt)
				require.Nil(t, refunds[0].ExternalRefundID)
				require.Equal(t, "RUB", refunds[0].Currency)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestRepository_UpdateRefund(t *testing.T) {
	for _, tt := range []struct {
		name                                                       string
		raw                                                        string
		local                                                      models.RefundStatus
		confirmed, completed, noWrite, conflict, mismatch, dbError bool
		next                                                       models.RefundStatus
	}{
		{name: "POST succeeded is still processing", raw: provider.StatusSucceeded, next: models.RefundProcessing},
		{name: "GET succeeded completes", raw: provider.StatusSucceeded, confirmed: true, next: models.RefundSucceeded, completed: true},
		{name: "GET canceled fails", raw: provider.StatusCanceled, confirmed: true, next: models.RefundFailed},
		{name: "GET pending waits", raw: provider.StatusPending, confirmed: true, next: models.RefundProcessing},
		{name: "future status remains reconcilable", raw: "future_status", confirmed: true, next: models.RefundProcessing},
		{name: "repeat success has no new effects", raw: provider.StatusSucceeded, local: models.RefundSucceeded, noWrite: true},
		{name: "stale POST pending cannot overwrite success", raw: provider.StatusPending, local: models.RefundSucceeded, noWrite: true},
		{name: "cancellation cannot overwrite success", raw: provider.StatusCanceled, local: models.RefundSucceeded, conflict: true},
		{name: "amount mismatch rolls back", raw: provider.StatusSucceeded, mismatch: true},
		{name: "database failure rolls back", raw: provider.StatusSucceeded, dbError: true, next: models.RefundProcessing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			id := uuid.New()
			local := tt.local
			if local == "" {
				local = models.RefundProcessing
			}
			currentProviderStatus := "created"
			if local == models.RefundSucceeded {
				currentProviderStatus = provider.StatusSucceeded
			}
			update := dto.RefundUpdate{RefundID: id, Provider: "yookassa", ExternalRefundID: "refund", ProviderPaymentID: repoTestExternalID, AmountMinor: 15000, Currency: "RUB", ProviderStatus: tt.raw, Confirmed: tt.confirmed}
			if tt.mismatch {
				update.AmountMinor++
			}
			repoExpectBegin(pool)
			pool.ExpectQuery(`FROM refund r JOIN payment_order po.*FOR UPDATE OF r`).WithArgs(id).WillReturnRows(pgxmock.NewRows([]string{"status", "external_id", "provider", "payment_id", "amount", "currency", "provider_status"}).AddRow(local, ptr("refund"), "yookassa", repoTestExternalID, int64(15000), "RUB", currentProviderStatus))
			if tt.conflict || tt.mismatch {
				repoExpectRollback(pool)
			} else if tt.noWrite {
				repoExpectCommit(pool)
			} else {
				write := pool.ExpectExec("UPDATE refund SET external_refund_id").WithArgs(id, "refund", tt.raw, tt.next, refundCompletionArgument{present: tt.completed}, "")
				if tt.dbError {
					write.WillReturnError(repoTestDBErr)
					repoExpectRollback(pool)
				} else {
					write.WillReturnResult(pgxmock.NewResult("UPDATE", 1))
					if tt.next == models.RefundFailed {
						pool.ExpectQuery(`SELECT author_id, payment_order_id, -amount_minor FROM author_balance_entry`).WithArgs(id).WillReturnRows(pgxmock.NewRows([]string{"author", "order", "amount"}).AddRow(repoTestAuthorID, repoTestOrderID, int64(15000)))
						pool.ExpectQuery(`SELECT id FROM author WHERE id = \$1 FOR UPDATE`).WithArgs(repoTestAuthorID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(repoTestAuthorID))
						pool.ExpectExec(`INSERT INTO author_balance_entry.*'refund_reversal'`).WithArgs(repoTestAuthorID, repoTestOrderID, id, int64(15000)).WillReturnResult(pgxmock.NewResult("INSERT", 1))
					}
					repoExpectCommit(pool)
				}
			}
			err := repo.UpdateRefund(context.Background(), update)
			if tt.conflict {
				require.ErrorIs(t, err, models.ErrPaymentOperationConflict)
			} else if tt.mismatch {
				require.ErrorIs(t, err, models.ErrPaymentOrderValidation)
			} else if tt.dbError {
				require.ErrorIs(t, err, repoTestDBErr)
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
