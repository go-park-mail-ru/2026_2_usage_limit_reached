package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	usecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	mockrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase/mock_monetization_usecase"
	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/mock_pkg_payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type refundableProvider struct {
	provider.Provider
	provider.RefundProvider
}

func TestUsecase_ProcessRefunds(t *testing.T) {
	for _, tt := range []struct {
		name                                                                                                                                 string
		existing, old, createError, getError, missing, mismatch, metadataMismatch, nilResult, writeError, canceled, pending, future, staleID bool
	}{
		{name: "creation success still requires a separate status GET"},
		{name: "known ID is checked without another POST", existing: true},
		{name: "timeout during creation keeps the same refund", createError: true},
		{name: "successful creation is not completion on GET outage", getError: true},
		{name: "pending is not completion", pending: true},
		{name: "provider cancellation maps to failure", canceled: true},
		{name: "unknown status remains processing", future: true},
		{name: "expired idempotence uses GET search", old: true},
		{name: "missing old refund never triggers new POST", old: true, missing: true},
		{name: "amount mismatch is rejected", existing: true, mismatch: true},
		{name: "metadata mismatch is rejected", existing: true, metadataMismatch: true},
		{name: "empty provider result is rejected", existing: true, nilResult: true},
		{name: "commit failure leaves result for retry", existing: true, writeError: true},
		{name: "status response cannot substitute the created refund", staleID: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := mockrepo.NewMockPaymentRepository(t)
			p := mock_pkg_payment_provider.NewMockProvider(t)
			refunds := mock_pkg_payment_provider.NewMockRefundProvider(t)
			uc := newPaymentUsecase(t, repo, refundableProvider{Provider: p, RefundProvider: refunds})
			id, started := uuid.New(), time.Now().Add(-time.Hour)
			if tt.old {
				started = time.Now().Add(-48 * time.Hour)
			}
			local := &models.Refund{ID: id, PaymentOrderID: orderID, Provider: "yookassa", ProviderPaymentID: "payment", AmountMinor: amountMinor, Currency: currency, Reason: "author_unavailable", Status: models.RefundProcessing, ProcessingStartedAt: &started}
			if tt.existing {
				local.ExternalRefundID = ptr("refund")
			}
			req := provider.RefundRequest{RefundID: id, ProviderPaymentID: "payment", AmountMinor: amountMinor, Currency: currency, Reason: local.Reason}
			result := &provider.RefundResult{RefundID: id, ExternalID: "refund", ProviderPaymentID: "payment", AmountMinor: amountMinor, Currency: currency, ProviderStatus: provider.StatusSucceeded}
			if tt.pending {
				result.ProviderStatus = provider.StatusPending
			}
			if tt.canceled {
				result.ProviderStatus = provider.StatusCanceled
			}
			if tt.future {
				result.ProviderStatus = "future_status"
			}
			if tt.mismatch {
				result.AmountMinor++
			}
			if tt.metadataMismatch {
				result.RefundID = uuid.New()
			}
			if tt.missing {
				result = &provider.RefundResult{ProviderStatus: provider.StatusNotFound}
			}
			if tt.nilResult {
				result = nil
			}
			p.EXPECT().Name().Return("yookassa").Once()
			repo.EXPECT().ClaimRefunds(mock.Anything, "yookassa", 10).Return([]*models.Refund{local}, nil).Once()
			if tt.existing {
				refunds.EXPECT().GetRefundStatus(mock.Anything, "refund").Return(result, nil).Once()
			} else if tt.old {
				refunds.EXPECT().FindRefund(mock.Anything, req, started, 10).Return(result, nil).Once()
			} else if tt.createError {
				refunds.EXPECT().CreateRefund(mock.Anything, req).Return(nil, context.DeadlineExceeded).Once()
			} else {
				created := *result
				refunds.EXPECT().CreateRefund(mock.Anything, req).Return(&created, nil).Once()
				repo.EXPECT().UpdateRefund(mock.Anything, mock.MatchedBy(func(u dto.RefundUpdate) bool {
					return !u.Confirmed && u.RefundID == id && u.ExternalRefundID == "refund"
				})).Return(nil).Once()
				if tt.staleID {
					result.ExternalID = "other-refund"
				}
				if tt.getError {
					refunds.EXPECT().GetRefundStatus(mock.Anything, "refund").Return(nil, context.DeadlineExceeded).Once()
				} else {
					refunds.EXPECT().GetRefundStatus(mock.Anything, "refund").Return(result, nil).Once()
				}
			}
			wantErr := tt.createError || tt.getError || tt.missing || tt.mismatch || tt.metadataMismatch || tt.nilResult || tt.writeError || tt.staleID
			if !wantErr || tt.writeError {
				var err error
				if tt.writeError {
					err = context.DeadlineExceeded
				}
				repo.EXPECT().UpdateRefund(mock.Anything, mock.MatchedBy(func(u dto.RefundUpdate) bool {
					return u.Confirmed && u.RefundID == id && u.ProviderStatus == result.ProviderStatus
				})).Return(err).Once()
			}
			count, err := uc.ProcessRefunds(context.Background(), 10)
			if wantErr {
				require.Error(t, err)
				require.Zero(t, count)
			} else {
				require.NoError(t, err)
				if tt.pending || tt.future {
					require.Zero(t, count)
				} else {
					require.Equal(t, 1, count)
				}
			}
		})
	}
}

func TestUsecase_ProcessRefunds_RetryKeepsRequest(t *testing.T) {
	repo := mockrepo.NewMockPaymentRepository(t)
	p := mock_pkg_payment_provider.NewMockProvider(t)
	refunds := mock_pkg_payment_provider.NewMockRefundProvider(t)
	uc := newPaymentUsecase(t, repo, refundableProvider{Provider: p, RefundProvider: refunds})
	started := time.Now().Add(-time.Hour)
	local := &models.Refund{ID: uuid.New(), PaymentOrderID: orderID, Provider: "yookassa", ProviderPaymentID: "payment", AmountMinor: amountMinor, Currency: currency, Reason: "author_unavailable", Status: models.RefundProcessing, ProcessingStartedAt: &started}
	p.EXPECT().Name().Return("yookassa").Twice()
	repo.EXPECT().ClaimRefunds(mock.Anything, "yookassa", 1).Return([]*models.Refund{local}, nil).Twice()
	req := provider.RefundRequest{RefundID: local.ID, ProviderPaymentID: "payment", AmountMinor: amountMinor, Currency: currency, Reason: local.Reason}
	refunds.EXPECT().CreateRefund(mock.Anything, req).Return(nil, context.DeadlineExceeded).Twice()
	for i := 0; i < 2; i++ {
		n, err := uc.ProcessRefunds(context.Background(), 1)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Zero(t, n)
	}
	require.Equal(t, models.RefundProcessing, local.Status)
	require.Nil(t, local.ExternalRefundID)
}

func TestUsecase_ProcessRefunds_InvalidLimit(t *testing.T) {
	uc, _, _, _, _ := newUsecase(t)
	_, err := uc.ProcessRefunds(context.Background(), 0)
	require.ErrorIs(t, err, usecase.ErrValidation)
}
