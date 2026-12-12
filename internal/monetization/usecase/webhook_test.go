package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	usecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func webhookResult(status string) *provider.ChargeResult {
	result := &provider.ChargeResult{PaymentOrderID: orderID, ExternalID: "provider-payment", ProviderStatus: status, AmountMinor: amountMinor, Currency: currency, CompletedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	switch status {
	case provider.StatusSucceeded:
		result.Status = provider.ChargeSucceeded
	case provider.StatusCanceled:
		result.Status = provider.ChargeCanceled
	case provider.StatusPending:
		result.Status = provider.ChargePending
	}
	return result
}

func TestUsecase_HandleYooKassaWebhook(t *testing.T) {
	for _, tt := range []struct {
		name, event, status string
		subscription        bool
		unavailable         bool
		identityError       bool
		applyError          bool
	}{
		{name: "donation succeeded", event: provider.WebhookPaymentSucceeded, status: provider.StatusSucceeded},
		{name: "donation canceled", event: provider.WebhookPaymentCanceled, status: provider.StatusCanceled},
		{name: "first subscription saves provider-confirmed method", event: provider.WebhookPaymentSucceeded, status: provider.StatusSucceeded, subscription: true},
		{name: "unavailable author is passed to existing compensation", event: provider.WebhookPaymentSucceeded, status: provider.StatusSucceeded, subscription: true, unavailable: true},
		{name: "identity outage must be retried", event: provider.WebhookPaymentSucceeded, status: provider.StatusSucceeded, subscription: true, identityError: true},
		{name: "database outage must be retried", event: provider.WebhookPaymentSucceeded, status: provider.StatusSucceeded, applyError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, repo, payments, p, identity := newUsecase(t)
			res := webhookResult(tt.status)
			res.PaymentMethod = &provider.SavedPaymentMethod{Saved: true, ID: "saved-token", Type: "bank_card", CardLast4: ptr("1234")}
			current := order(models.StatusProcessing)
			current.Provider = "yookassa"
			if tt.subscription {
				current.Purpose = models.PurposeSubscriptionPeriod
			}
			p.EXPECT().Name().Return("yookassa").Once()
			p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(res, nil).Once()
			payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			if tt.subscription {
				authorID := uuid.New()
				repo.EXPECT().GetSubscriptionAuthorByPayment(mock.Anything, orderID).Return(authorID, nil).Once()
				call := identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID})
				if tt.identityError {
					call.Return(nil, context.DeadlineExceeded).Once()
				} else if tt.unavailable {
					call.Return(nil, nil).Once()
				} else {
					call.Return(activeIdentityAuthor(authorID), nil).Once()
				}
			}
			if !tt.identityError {
				call := payments.EXPECT().ApplyPaymentWebhook(mock.Anything, mock.MatchedBy(func(event dto.VerifiedPaymentWebhook) bool {
					return event.Provider == "yookassa" && event.EventKind == tt.event && event.Payment.OrderID == orderID && event.Payment.ProviderPaymentID == "provider-payment" && event.Payment.ProviderStatus == tt.status && event.Payment.ChargedAmountMinor == amountMinor && event.Payment.PaymentMethod.ProviderMethodID == "saved-token" && event.Payment.PaymentMethod.Saved && event.SubscriptionAuthorUnavailable == tt.unavailable
				}))
				if tt.applyError {
					call.Return(context.DeadlineExceeded).Once()
				} else {
					call.Return(nil).Once()
				}
			}
			err := uc.HandleYooKassaWebhook(context.Background(), tt.event, "provider-payment")
			if tt.identityError || tt.applyError {
				require.ErrorIs(t, err, context.DeadlineExceeded)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestUsecase_HandleYooKassaWebhook_RejectsUnverifiedResults(t *testing.T) {
	for _, tt := range []struct {
		name          string
		mutate        func(*provider.ChargeResult)
		wrongProvider bool
		wrongID       bool
		lookupError   bool
		apiError      bool
		want          error
	}{
		{name: "external ID mismatch", mutate: func(r *provider.ChargeResult) { r.ExternalID = "another-payment" }, want: usecase.ErrValidation},
		{name: "missing metadata", mutate: func(r *provider.ChargeResult) { r.PaymentOrderID = uuid.Nil }, want: usecase.ErrValidation},
		{name: "status not confirmed", mutate: func(r *provider.ChargeResult) {
			r.ProviderStatus = provider.StatusPending
			r.Status = provider.ChargePending
		}, want: usecase.ErrConflict},
		{name: "unknown API status", mutate: func(r *provider.ChargeResult) { r.ProviderStatus = "future_status" }, want: usecase.ErrConflict},
		{name: "invalid internal status", mutate: func(r *provider.ChargeResult) { r.Status = provider.ChargeCanceled }, want: usecase.ErrValidation},
		{name: "invalid amount", mutate: func(r *provider.ChargeResult) { r.AmountMinor = 0 }, want: usecase.ErrValidation},
		{name: "unsupported currency", mutate: func(r *provider.ChargeResult) { r.Currency = "USD" }, want: usecase.ErrValidation},
		{name: "missing capture timestamp", mutate: func(r *provider.ChargeResult) { r.CompletedAt = time.Time{} }, want: usecase.ErrValidation},
		{name: "local provider mismatch", wrongProvider: true, want: usecase.ErrValidation},
		{name: "local external ID mismatch", wrongID: true, want: usecase.ErrConflict},
		{name: "missing local order", lookupError: true, want: usecase.ErrNotFound},
		{name: "API unavailable", apiError: true, want: context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, _, payments, p, _ := newUsecase(t)
			res := webhookResult(provider.StatusSucceeded)
			if tt.mutate != nil {
				tt.mutate(res)
			}
			p.EXPECT().Name().Return("yookassa").Once()
			if tt.apiError {
				p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(&provider.ChargeResult{}, context.DeadlineExceeded).Once()
			} else {
				p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(res, nil).Once()
			}
			if tt.wrongProvider || tt.wrongID || tt.lookupError {
				current := order(models.StatusProcessing)
				current.Provider = "yookassa"
				if tt.wrongProvider {
					current.Provider = "mock"
				}
				if tt.wrongID {
					current.ProviderPaymentID = ptr("another-payment")
				}
				if tt.lookupError {
					payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(nil, models.ErrPaymentOrderNotFound).Once()
				} else {
					payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
				}
			}
			require.ErrorIs(t, uc.HandleYooKassaWebhook(context.Background(), provider.WebhookPaymentSucceeded, "provider-payment"), tt.want)
		})
	}
}

func TestUsecase_HandleYooKassaWebhook_InactiveProvider(t *testing.T) {
	uc, _, _, p, _ := newUsecase(t)
	p.EXPECT().Name().Return("mock").Once()
	require.ErrorIs(t, uc.HandleYooKassaWebhook(context.Background(), provider.WebhookPaymentSucceeded, "provider-payment"), usecase.ErrValidation)
}
