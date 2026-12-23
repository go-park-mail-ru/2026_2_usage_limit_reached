package usecase_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentsusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase/mock_monetization_usecase"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/mock_pkg_payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func newPaymentUsecase(
	t *testing.T,
	repo *mock_monetization_usecase.MockPaymentRepository,
	provider paymentprovider.Provider,
) *paymentsusecase.MonetizationUsecase {
	return paymentsusecase.New(
		mock_monetization_usecase.NewMockMonetizationRepository(t),
		repo,
		provider,
		mock_monetization_usecase.NewMockIdentityClient(t),
		testutils.SetupValidator(),
	)
}

var orderID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

const (
	amountMinor = int64(15000)
	currency    = "RUB"
)

func order(status models.PaymentOrderStatus) *models.PaymentOrder {
	return &models.PaymentOrder{
		ID:                  orderID,
		Status:              status,
		ExpectedAmountMinor: amountMinor,
		Currency:            currency,
		Provider:            models.PaymentProviderMock,
		ProviderStatus:      models.ProviderStatusCreated,
	}
}

func chargeRequest(savePaymentMethod bool) paymentprovider.ChargeRequest {
	return paymentprovider.ChargeRequest{
		PaymentOrderID:    orderID,
		AmountMinor:       amountMinor,
		Currency:          currency,
		SavePaymentMethod: savePaymentMethod,
	}
}

func expectPendingOrder(repo *mock_monetization_usecase.MockPaymentRepository, status models.PaymentOrderStatus) {
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(status), nil).Once()
}

func TestPaymentUsecase_Pay(t *testing.T) {
	repoErr := errors.New("db down")
	chargeErr := errors.New("provider unavailable")
	completedAt := time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		saveMethod     bool
		mockBehavior   func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider)
		expectedStatus models.PaymentOrderStatus
		expectedErr    error
	}{
		{
			name: "Non-pending order is returned without charge",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, _ *mock_pkg_payment_provider.MockProvider) {
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusPaid), nil).Once()
			},
			expectedStatus: models.StatusPaid,
		},
		{
			name: "Order lookup error is mapped",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, _ *mock_pkg_payment_provider.MockProvider) {
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(nil, models.ErrPaymentOrderNotFound).Once()
			},
			expectedErr: paymentsusecase.ErrNotFound,
		},
		{
			name: "Unsupported provider is rejected",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				current := order(models.StatusPending)
				current.Provider = "other"
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			},
			expectedErr: paymentsusecase.ErrValidation,
		},
		{
			name: "Payment start error is mapped",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).Return(nil, false, repoErr).Once()
			},
			expectedErr: repoErr,
		},
		{
			name: "Expired pending order is not charged",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusPending), false, nil).Once()
			},
			expectedStatus: models.StatusPending,
		},
		{
			name: "Provider charge error leaves order processing",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(&paymentprovider.ChargeResult{}, chargeErr).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
			},
			expectedStatus: models.StatusProcessing,
			expectedErr:    chargeErr,
		},
		{
			name:       "Explicit save method choice reaches provider",
			saveMethod: true,
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).
					Return(&paymentprovider.ChargeResult{
						Status:      paymentprovider.ChargePending,
						ExternalID:  "provider-payment-1",
						AmountMinor: amountMinor,
						Currency:    currency,
					}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(func() *models.PaymentOrder { o := order(models.StatusProcessing); o.SavePaymentMethod = true; return o }(), true, nil).Once()
				repo.EXPECT().RecordPendingPayment(
					mock.Anything, orderID, "provider-payment-1", string(paymentprovider.ChargePending), (*string)(nil),
				).Return(nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusProcessing), nil).Once()
			},
			expectedStatus: models.StatusProcessing,
		},
		{
			name:       "Successful charge completes payment and returns final order state",
			saveMethod: true,
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {

				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(&paymentprovider.ChargeResult{
					Status:        paymentprovider.ChargeSucceeded,
					ExternalID:    "provider-payment-2",
					AmountMinor:   amountMinor,
					Currency:      currency,
					CompletedAt:   completedAt,
					PaymentMethod: &paymentprovider.SavedPaymentMethod{Saved: true, ID: "saved-method", Type: "bank_card"},
				}, nil).Once()
				started := order(models.StatusProcessing)
				started.SavePaymentMethod = true
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(started, true, nil).Once()
				repo.EXPECT().CompleteSuccessfulPayment(mock.Anything, mock.MatchedBy(func(payment dto.PaymentToComplete) bool {
					return payment.OrderID == orderID &&
						payment.ProviderPaymentID == "provider-payment-2" &&
						payment.ChargedAmountMinor == amountMinor &&
						payment.ChargedCurrency == currency &&
						payment.ProviderStatus == string(paymentprovider.ChargeSucceeded) &&
						payment.CompletedAt.Equal(completedAt) &&
						payment.PaymentMethod != nil && payment.PaymentMethod.Saved &&
						payment.PaymentMethod.ProviderMethodID == "saved-method" &&
						payment.PaymentMethod.MethodType == "bank_card"
				})).Return(false, nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusPaid), nil).Once()
			},
			expectedStatus: models.StatusPaid,
		},
		{
			name: "Failed charge fails order and returns final status",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(&paymentprovider.ChargeResult{
					Status:        paymentprovider.ChargeCanceled,
					FailureReason: "insufficient funds",
				}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().FailPayment(
					mock.Anything, orderID, string(paymentprovider.ChargeCanceled), "insufficient funds",
				).Return(nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusFailed), nil).Once()
			},
			expectedStatus: models.StatusFailed,
		},
		{
			name: "Provider failure reason defaults when missing",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(&paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().FailPayment(
					mock.Anything, orderID, string(paymentprovider.ChargeNotFound), "payment not found by provider",
				).Return(nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusFailed), nil).Once()
			},
			expectedStatus: models.StatusFailed,
		},
		{
			name: "Unknown provider status is returned as error",
			mockBehavior: func(repo *mock_monetization_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(&paymentprovider.ChargeResult{Status: "unknown"}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(models.StatusProcessing), nil).Once()
			},
			expectedStatus: models.StatusProcessing,
			expectedErr:    errors.New(`unknown provider charge status "unknown"`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockPaymentRepository(t)
			provider := mock_pkg_payment_provider.NewMockProvider(t)
			tt.mockBehavior(repo, provider)

			uc := newPaymentUsecase(t, repo, provider)
			status, err := uc.Pay(context.Background(), orderID)

			if tt.expectedStatus == "" {
				require.Nil(t, status)
			} else {
				require.NotNil(t, status)
				require.Equal(t, string(tt.expectedStatus), status.Status)
			}
			if tt.expectedErr != nil {
				if tt.name == "Unknown provider status is returned as error" {
					require.ErrorContains(t, err, tt.expectedErr.Error())
				} else {
					require.ErrorIs(t, err, tt.expectedErr)
				}
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPaymentUsecase_ReconcileProcessingOrders(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)

	repo.EXPECT().GetProcessingOrders(mock.Anything, 25).
		Return([]dto.PaymentOrderToReconcile{{
			OrderID:           orderID,
			Provider:          models.PaymentProviderMock,
			ProviderPaymentID: "external-payment",
		}}, nil).Once()
	current := order(models.StatusProcessing)
	current.ProviderPaymentID = ptr("external-payment")
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
	provider.EXPECT().GetPaymentStatus(mock.Anything, "external-payment").
		Return(&paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}, nil).Once()
	repo.EXPECT().FailPayment(
		mock.Anything, orderID, string(paymentprovider.ChargeNotFound), "payment not found by provider",
	).Return(nil).Once()

	reconciled, err := uc.ReconcileProcessingOrders(context.Background(), 25)

	require.NoError(t, err)
	require.Equal(t, 1, reconciled)
}

func TestPaymentUsecase_CancelExpiredOrders(t *testing.T) {
	const limit = 25

	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	repo.EXPECT().CancelExpiredOrders(mock.Anything, limit).Return(3, nil).Once()
	uc := newPaymentUsecase(t, repo, provider)

	count, err := uc.CancelExpiredOrders(context.Background(), limit)

	require.NoError(t, err)
	require.Equal(t, 3, count)
}

func TestPaymentUsecase_Pay_RejectsEmptyOrderID(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)

	status, err := uc.Pay(context.Background(), uuid.Nil)

	require.Empty(t, status)
	require.ErrorIs(t, err, paymentsusecase.ErrValidation)
}

func TestPaymentUsecase_Pay_Retry(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     models.PaymentOrderStatus
		externalID bool
		link       bool
		old        bool
		fetch      bool
		charge     bool
		wantErr    bool
	}{
		{name: "processing returns saved redirect", status: models.StatusProcessing, externalID: true, link: true},
		{name: "processing fetches missing redirect", status: models.StatusProcessing, externalID: true, fetch: true},
		{name: "uncertain creation repeats same request", status: models.StatusProcessing, charge: true},
		{name: "expired idempotency window requires reconciliation", status: models.StatusProcessing, old: true, wantErr: true},
		{name: "paid never charges", status: models.StatusPaid, externalID: true, link: true},
		{name: "canceled never charges", status: models.StatusCanceled, externalID: true},
		{name: "failed never charges", status: models.StatusFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockPaymentRepository(t)
			provider := mock_pkg_payment_provider.NewMockProvider(t)
			current := order(tt.status)
			current.CreatedAt = time.Now()
			current.SavePaymentMethod = true
			externalID, link := "external-retry", "https://example.test/confirm"
			if tt.externalID {
				current.ProviderPaymentID = &externalID
			}
			if tt.link {
				current.ConfirmationURL = &link
			}
			if tt.old {
				current.CreatedAt = time.Now().Add(-25 * time.Hour)
			}
			repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			if tt.status == models.StatusProcessing {
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			}
			response := &paymentprovider.ChargeResult{
				Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: externalID,
				ConfirmationURL: link, AmountMinor: amountMinor, Currency: currency,
			}
			if tt.fetch {
				provider.EXPECT().GetPaymentStatus(mock.Anything, externalID).Return(response, nil).Once()
			}
			if tt.charge {
				repo.EXPECT().StartPayment(mock.Anything, orderID).Return(current, true, nil).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(response, nil).Once()
			}
			if tt.fetch || tt.charge {
				repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, externalID, "pending", &link).Return(nil).Once()
				final := *current
				final.ProviderPaymentID, final.ConfirmationURL = &externalID, &link
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(&final, nil).Once()
			}
			got, err := newPaymentUsecase(t, repo, provider).Pay(context.Background(), orderID)
			if tt.wantErr {
				require.ErrorContains(t, err, "reconciliation required")
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, orderID, got.PaymentOrderID)
			require.Equal(t, string(tt.status), got.Status)
			if tt.status == models.StatusProcessing && !tt.wantErr {
				require.Equal(t, &link, got.ConfirmationURL)
			} else {
				require.Nil(t, got.ConfirmationURL)
			}
		})
	}
}

func TestPaymentUsecase_Pay_ConcurrentCompletion(t *testing.T) {
	for _, tt := range []struct {
		name             string
		recordErr        error
		latestStatus     models.PaymentOrderStatus
		providerStatus   models.PaymentProviderStatus
		differentPayment bool
		succeededResult  bool
		wantErr          bool
	}{
		{name: "webhook completed before create response", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusPaid, providerStatus: models.ProviderStatusSucceeded},
		{name: "failed remains eligible for late success", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusFailed, wantErr: true},
		{name: "local cancellation does not confirm provider result", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusCanceled, wantErr: true},
		{name: "paid requires provider confirmation", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusPaid, wantErr: true},
		{name: "another payment cannot resolve conflict", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusPaid, providerStatus: models.ProviderStatusSucceeded, differentPayment: true, wantErr: true},
		{name: "conflicting successful result is not hidden", recordErr: models.ErrPaymentOperationConflict, latestStatus: models.StatusPaid, providerStatus: models.ProviderStatusSucceeded, succeededResult: true, wantErr: true},
		{name: "database error is not hidden", recordErr: errors.New("database unavailable"), latestStatus: models.StatusProcessing, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockPaymentRepository(t)
			provider := mock_pkg_payment_provider.NewMockProvider(t)
			expectPendingOrder(repo, models.StatusPending)
			provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			repo.EXPECT().StartPayment(mock.Anything, orderID).Return(order(models.StatusProcessing), true, nil).Once()
			externalID, link := "external-race", "https://example.test/confirm"
			response := &paymentprovider.ChargeResult{
				Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: externalID, ConfirmationURL: link,
			}
			if tt.succeededResult {
				response.Status = paymentprovider.ChargeSucceeded
				response.ProviderStatus = "succeeded"
				repo.EXPECT().CompleteSuccessfulPayment(mock.Anything, mock.Anything).Return(false, tt.recordErr).Once()
			} else {
				repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, externalID, "pending", &link).Return(tt.recordErr).Once()
			}
			provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(response, nil).Once()
			latest := order(tt.latestStatus)
			latest.ProviderPaymentID = &externalID
			latest.ProviderStatus = tt.providerStatus
			if tt.differentPayment {
				otherID := "another-payment"
				latest.ProviderPaymentID = &otherID
			}
			repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(latest, nil).Once()
			got, err := newPaymentUsecase(t, repo, provider).Pay(context.Background(), orderID)
			if tt.wantErr {
				require.ErrorIs(t, err, tt.recordErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, string(tt.latestStatus), got.Status)
		})
	}
}

func TestPaymentUsecase_Pay_RejectedPaymentKeepsExternalID(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	expectPendingOrder(repo, models.StatusPending)
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
	repo.EXPECT().StartPayment(mock.Anything, orderID).Return(order(models.StatusProcessing), true, nil).Once()
	provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(&paymentprovider.ChargeResult{
		Status: paymentprovider.ChargeCanceled, ProviderStatus: "canceled", ExternalID: "rejected-id", FailureReason: "canceled_by_user",
	}, nil).Once()
	repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, "rejected-id", "canceled", (*string)(nil)).Return(nil).Once()
	repo.EXPECT().FailPayment(mock.Anything, orderID, "canceled", "canceled_by_user").Return(nil).Once()
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(models.StatusFailed), nil).Once()
	got, err := newPaymentUsecase(t, repo, provider).Pay(context.Background(), orderID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
}

func TestPaymentUsecase_Pay_ConcurrentRequests(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)
	var mu sync.Mutex
	current := *order(models.StatusPending)
	arrivals := 0
	ready := make(chan struct{})
	externalID, link := "concurrent-payment", "https://example.test/confirm"
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).RunAndReturn(func(context.Context, uuid.UUID) (*models.PaymentOrder, error) {
		mu.Lock()
		defer mu.Unlock()
		snapshot := current
		return &snapshot, nil
	}).Times(4)
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	repo.EXPECT().StartPayment(mock.Anything, orderID).Return(order(models.StatusProcessing), true, nil).Twice()
	provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).RunAndReturn(func(ctx context.Context, req paymentprovider.ChargeRequest) (*paymentprovider.ChargeResult, error) {
		mu.Lock()
		arrivals++
		if arrivals == 2 {
			close(ready)
		}
		mu.Unlock()
		select {
		case <-ready:
		case <-ctx.Done():
			return &paymentprovider.ChargeResult{}, ctx.Err()
		}
		return &paymentprovider.ChargeResult{Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: externalID, ConfirmationURL: link}, nil
	}).Twice()
	repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, externalID, "pending", &link).RunAndReturn(func(context.Context, uuid.UUID, string, string, *string) error {
		mu.Lock()
		defer mu.Unlock()
		current.Status, current.ProviderPaymentID, current.ConfirmationURL = models.StatusProcessing, &externalID, &link
		return nil
	}).Twice()
	type outcome struct {
		result dto.PaymentResult
		err    error
	}
	results := make(chan outcome, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for range 2 {
		go func() { result, err := uc.Pay(ctx, orderID); results <- outcome{*result, err} }()
	}
	for range 2 {
		got := <-results
		require.NoError(t, got.err)
		require.Equal(t, "processing", got.result.Status)
		require.Equal(t, &link, got.result.ConfirmationURL)
	}
}

func TestPaymentUsecase_Pay_RetryAfterTransportError(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)
	initial, processing := order(models.StatusPending), order(models.StatusProcessing)
	initial.SavePaymentMethod, processing.SavePaymentMethod = true, true
	initial.CreatedAt, processing.CreatedAt = time.Now(), time.Now()
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(initial, nil).Once()
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(processing, nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	repo.EXPECT().StartPayment(mock.Anything, orderID).Return(processing, true, nil).Twice()
	provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(&paymentprovider.ChargeResult{}, context.DeadlineExceeded).Once()
	externalID, link := "retried-payment", "https://example.test/confirm"
	provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(&paymentprovider.ChargeResult{
		Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: externalID, ConfirmationURL: link,
	}, nil).Once()
	repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, externalID, "pending", &link).Return(nil).Once()
	final := *processing
	final.ProviderPaymentID, final.ConfirmationURL = &externalID, &link
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(&final, nil).Once()
	first, err := uc.Pay(context.Background(), orderID)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, "processing", first.Status)
	second, err := uc.Pay(context.Background(), orderID)
	require.NoError(t, err)
	require.Equal(t, &link, second.ConfirmationURL)
}

func TestPaymentUsecase_GetPayment(t *testing.T) {
	payerID := uuid.New()
	for _, tt := range []struct {
		name       string
		status     models.PaymentOrderStatus
		foreign    bool
		emptyOrder bool
		repoErr    error
		wantErr    error
	}{
		{name: "pending is not confirmed by return", status: models.StatusPending},
		{name: "processing retains confirmation URL", status: models.StatusProcessing},
		{name: "paid omits confirmation URL", status: models.StatusPaid},
		{name: "failed omits confirmation URL", status: models.StatusFailed},
		{name: "canceled omits confirmation URL", status: models.StatusCanceled},
		{name: "another user's order is hidden", status: models.StatusProcessing, foreign: true, wantErr: paymentsusecase.ErrNotFound},
		{name: "missing order", repoErr: models.ErrPaymentOrderNotFound, wantErr: paymentsusecase.ErrNotFound},
		{name: "repository error", repoErr: context.DeadlineExceeded, wantErr: context.DeadlineExceeded},
		{name: "empty repository result", emptyOrder: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockPaymentRepository(t)
			provider := mock_pkg_payment_provider.NewMockProvider(t)
			current := order(tt.status)
			current.PayerID = payerID
			link := "https://example.test/confirm"
			current.ConfirmationURL = &link
			if tt.foreign {
				current.PayerID = uuid.New()
			}
			if tt.emptyOrder || tt.repoErr != nil {
				current = nil
			}
			repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, tt.repoErr).Once()
			got, err := newPaymentUsecase(t, repo, provider).GetPayment(context.Background(), payerID, orderID)
			if tt.emptyOrder {
				require.ErrorContains(t, err, "empty order")
				require.Nil(t, got)
				return
			}
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, orderID, got.PaymentOrderID)
			require.Equal(t, string(tt.status), got.Status)
			if tt.status == models.StatusPending || tt.status == models.StatusProcessing {
				require.Equal(t, &link, got.ConfirmationURL)
			} else {
				require.Nil(t, got.ConfirmationURL)
			}
		})
	}
}

func TestPaymentUsecase_GetPayment_EmptyIDs(t *testing.T) {
	for _, ids := range [][2]uuid.UUID{{uuid.Nil, orderID}, {uuid.New(), uuid.Nil}} {
		repo := mock_monetization_usecase.NewMockPaymentRepository(t)
		provider := mock_pkg_payment_provider.NewMockProvider(t)
		got, err := newPaymentUsecase(t, repo, provider).GetPayment(context.Background(), ids[0], ids[1])
		require.ErrorIs(t, err, paymentsusecase.ErrValidation)
		require.Nil(t, got)
	}
}

func TestPaymentUsecase_Pay_SavedMethod(t *testing.T) {
	for _, tt := range []struct {
		name             string
		foreign          bool
		disabled         bool
		providerMismatch bool
		missing          bool
		emptyToken       bool
		renewal          bool
		noMethod         bool
		retry            bool
	}{
		{name: "own card without default substitution"},
		{name: "subscription renewal uses fixed card", renewal: true},
		{name: "uncertain renewal repeats fixed card", renewal: true, retry: true},
		{name: "foreign card", foreign: true},
		{name: "disabled card", disabled: true},
		{name: "different provider", providerMismatch: true},
		{name: "unknown method", missing: true},
		{name: "empty provider token", emptyToken: true},
		{name: "renewal without method cannot redirect", renewal: true, noMethod: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, repo, payments, provider, _ := newUsecase(t)
			current := order(models.StatusPending)
			current.PayerID = uuid.New()
			current.PaymentMethodID = ptr(uuid.New())
			current.CreatedAt = time.Now()
			if tt.renewal {
				current.Origin = models.OriginAutoRenewal
			}
			if tt.retry {
				current.Status = models.StatusProcessing
			}
			if tt.noMethod {
				current.PaymentMethodID = nil
			}
			payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			token := "subscription-card-token"
			method := &models.PaymentMethod{ID: uuid.New(), UserID: current.PayerID, Provider: models.PaymentProviderMock, ProviderMethodID: token}
			if tt.foreign {
				method.UserID = uuid.New()
			}
			if tt.disabled {
				method.DisabledAt = ptr(time.Now())
			}
			if tt.providerMismatch {
				method.Provider = "other"
			}
			if tt.emptyToken {
				method.ProviderMethodID = ""
			}
			if !tt.noMethod {
				expectation := repo.EXPECT().GetPaymentMethodByIDForUser(mock.Anything, current.PayerID, *current.PaymentMethodID)
				if tt.missing {
					expectation.Return(nil, models.ErrPaymentMethodNotFound).Once()
				} else {
					expectation.Return(method, nil).Once()
				}
			}
			rejected := tt.foreign || tt.disabled || tt.providerMismatch || tt.missing || tt.emptyToken || tt.noMethod
			if !rejected {
				processing := *current
				processing.Status = models.StatusProcessing
				payments.EXPECT().StartPayment(mock.Anything, orderID).Return(&processing, true, nil).Once()
				req := chargeRequest(false)
				req.ProviderMethodID = &token
				provider.EXPECT().Charge(mock.Anything, req).Return(&paymentprovider.ChargeResult{Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: "saved-card-payment"}, nil).Once()
				payments.EXPECT().RecordPendingPayment(mock.Anything, orderID, "saved-card-payment", "pending", (*string)(nil)).Return(nil).Once()
				payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(&processing, nil).Once()
			}
			result, err := uc.Pay(context.Background(), orderID)
			if rejected {
				if tt.foreign || tt.missing {
					require.ErrorIs(t, err, paymentsusecase.ErrNotFound)
				} else {
					require.ErrorIs(t, err, paymentsusecase.ErrValidation)
				}
			} else {
				require.NoError(t, err)
				require.Equal(t, "processing", result.Status)
			}
		})
	}
}

func ptr[T any](value T) *T { return &value }

func TestPaymentUsecase_Pay_SavedMethodRetryAfterTimeout(t *testing.T) {
	uc, repo, payments, provider, _ := newUsecase(t)
	userID, methodID := uuid.New(), uuid.New()
	pending, processing := order(models.StatusPending), order(models.StatusProcessing)
	for _, current := range []*models.PaymentOrder{pending, processing} {
		current.PayerID = userID
		current.PaymentMethodID = &methodID
		current.Origin = models.OriginAutoRenewal
		current.CreatedAt = time.Now()
	}
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(pending, nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(processing, nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	token := "subscription-card"
	repo.EXPECT().GetPaymentMethodByIDForUser(mock.Anything, userID, methodID).Return(&models.PaymentMethod{ID: methodID, UserID: userID, Provider: models.PaymentProviderMock, ProviderMethodID: token}, nil).Twice()
	payments.EXPECT().StartPayment(mock.Anything, orderID).Return(processing, true, nil).Twice()
	req := chargeRequest(false)
	req.ProviderMethodID = &token
	provider.EXPECT().Charge(mock.Anything, req).Return(&paymentprovider.ChargeResult{}, context.DeadlineExceeded).Once()
	provider.EXPECT().Charge(mock.Anything, req).Return(&paymentprovider.ChargeResult{Status: paymentprovider.ChargePending, ExternalID: "renewal-payment", ProviderStatus: "pending"}, nil).Once()
	payments.EXPECT().RecordPendingPayment(mock.Anything, orderID, "renewal-payment", "pending", (*string)(nil)).Return(nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(processing, nil).Once()
	first, err := uc.Pay(context.Background(), orderID)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, "processing", first.Status)
	second, err := uc.Pay(context.Background(), orderID)
	require.NoError(t, err)
	require.Equal(t, "processing", second.Status)
}

type searchableProvider struct {
	paymentprovider.Provider
	paymentprovider.PaymentFinder
}

func TestPaymentUsecase_ReconcileYooKassa(t *testing.T) {
	for _, tt := range []struct {
		name                                                                                                        string
		status                                                                                                      string
		pending, canceled, apiError, notFound, mismatch, wrongMetadata, applyError, alreadyClosed, paidSubscription bool
		racePaid, closedPaid                                                                                        bool
	}{
		{name: "missed succeeded notification is applied atomically"},
		{name: "canceled subscription completes cleanup", canceled: true, paidSubscription: true},
		{name: "pending refreshes confirmation", pending: true},
		{name: "pending cannot overwrite concurrent webhook success", pending: true, racePaid: true},
		{name: "unknown provider state remains reconcilable", pending: true, status: "future_status"},
		{name: "API unavailable preserves processing", apiError: true},
		{name: "404 cannot prove failed creation", notFound: true},
		{name: "different external ID is rejected", mismatch: true},
		{name: "different metadata is rejected", wrongMetadata: true},
		{name: "database failure is retried", applyError: true},
		{name: "concurrently canceled order is skipped", alreadyClosed: true},
		{name: "concurrently paid donation is skipped", alreadyClosed: true, closedPaid: true},
		{name: "paid manual subscription still needs activation", paidSubscription: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, repo, payments, p, identity := newUsecase(t)
			current := order(models.StatusProcessing)
			current.Provider, current.ProviderPaymentID = "yookassa", ptr("provider-payment")
			if tt.alreadyClosed {
				current.Status = models.StatusCanceled
				if tt.closedPaid {
					current.Status = models.StatusPaid
				}
			}
			if tt.paidSubscription {
				current.Purpose = models.PurposeSubscriptionPeriod
				if !tt.canceled {
					current.Status = models.StatusPaid
				}
			}
			payments.EXPECT().GetProcessingOrders(mock.Anything, 10).Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: "yookassa", ProviderPaymentID: "provider-payment"}}, nil).Once()
			payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			p.EXPECT().Name().Return("yookassa").Once()
			res := webhookResult(paymentprovider.StatusSucceeded)
			res.ConfirmationURL = "https://example.test/pay"
			if tt.pending {
				res = webhookResult(paymentprovider.StatusPending)
				res.ConfirmationURL = "https://example.test/pay"
				if tt.status != "" {
					res.ProviderStatus = tt.status
				}
			}
			if tt.canceled {
				res = webhookResult(paymentprovider.StatusCanceled)
			}
			if tt.mismatch {
				res.ExternalID = "another-payment"
			}
			if tt.wrongMetadata {
				res.PaymentOrderID = uuid.New()
			}
			if tt.notFound {
				res = &paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}
			}
			if !tt.alreadyClosed {
				if tt.apiError {
					p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(&paymentprovider.ChargeResult{}, context.DeadlineExceeded).Once()
				} else {
					p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(res, nil).Once()
				}
				if !tt.apiError && !tt.notFound && !tt.mismatch && !tt.wrongMetadata {
					if tt.pending {
						var recordErr error
						if tt.racePaid {
							recordErr = models.ErrPaymentOperationConflict
							paid := *current
							paid.Status, paid.ProviderStatus = models.StatusPaid, models.ProviderStatusSucceeded
							payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(&paid, nil).Once()
						}
						payments.EXPECT().RecordPendingPayment(mock.Anything, orderID, res.ExternalID, res.ProviderStatus, ptr(res.ConfirmationURL)).Return(recordErr).Once()
					} else {
						payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
						if tt.paidSubscription && !tt.canceled {
							authorID := uuid.New()
							repo.EXPECT().GetSubscriptionAuthorByPayment(mock.Anything, orderID).Return(authorID, nil).Once()
							identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
						}
						var err error
						if tt.applyError {
							err = errors.New("commit failed")
						}
						payments.EXPECT().ApplyPaymentWebhook(mock.Anything, mock.MatchedBy(func(event dto.VerifiedPaymentWebhook) bool {
							return event.Payment.OrderID == orderID && event.Payment.ProviderPaymentID == res.ExternalID && event.Payment.ProviderStatus == res.ProviderStatus
						})).Return(err).Once()
					}
				}
			}
			count, err := uc.ReconcileProcessingOrders(context.Background(), 10)
			if tt.apiError || tt.notFound || tt.mismatch || tt.wrongMetadata || tt.applyError {
				require.Error(t, err)
				require.Zero(t, count)
			} else {
				require.NoError(t, err)
				if tt.pending || tt.alreadyClosed {
					require.Zero(t, count)
				} else {
					require.Equal(t, 1, count)
				}
			}
		})
	}
}

func TestPaymentUsecase_ReconcileUnknownPaymentAfterRetention(t *testing.T) {
	for _, tt := range []struct {
		name              string
		missing, apiError bool
	}{
		{name: "read-only search restores payment ID"}, {name: "absent result does not permit a new charge", missing: true}, {name: "search error leaves processing", apiError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_monetization_usecase.NewMockPaymentRepository(t)
			p := mock_pkg_payment_provider.NewMockProvider(t)
			finder := mock_pkg_payment_provider.NewMockPaymentFinder(t)
			uc := newPaymentUsecase(t, repo, searchableProvider{Provider: p, PaymentFinder: finder})
			current := order(models.StatusProcessing)
			current.Provider, current.CreatedAt = "yookassa", time.Now().Add(-48*time.Hour)
			repo.EXPECT().GetProcessingOrders(mock.Anything, 10).Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: "yookassa"}}, nil).Once()
			repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			p.EXPECT().Name().Return("yookassa").Once()
			res := webhookResult(paymentprovider.StatusPending)
			var findErr error
			if tt.missing {
				res = &paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}
			}
			if tt.apiError {
				findErr = context.DeadlineExceeded
			}
			finder.EXPECT().FindPayment(mock.Anything, orderID, current.CreatedAt, 10).Return(res, findErr).Once()
			if !tt.missing && !tt.apiError {
				repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, res.ExternalID, res.ProviderStatus, (*string)(nil)).Return(nil).Once()
			}
			count, err := uc.ReconcileProcessingOrders(context.Background(), 10)
			require.Zero(t, count)
			if tt.missing || tt.apiError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestPaymentUsecase_ReconcileCreationTimeoutKeepsIdempotence(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	p := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, p)
	current := order(models.StatusProcessing)
	current.Provider, current.CreatedAt, current.SavePaymentMethod = "yookassa", time.Now().Add(-time.Hour), true
	repo.EXPECT().GetProcessingOrders(mock.Anything, 1).Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: "yookassa"}}, nil).Times(2)
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Times(4)
	p.EXPECT().Name().Return("yookassa").Times(4)
	repo.EXPECT().StartPayment(mock.Anything, orderID).Return(current, true, nil).Times(2)
	p.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(&paymentprovider.ChargeResult{}, context.DeadlineExceeded).Times(2)
	for i := 0; i < 2; i++ {
		count, err := uc.ReconcileProcessingOrders(context.Background(), 1)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Zero(t, count)
	}
	require.Equal(t, models.StatusProcessing, current.Status)
	require.Nil(t, current.ProviderPaymentID)
}

func TestPaymentUsecase_ReconcileCreationRetryRestoresRedirect(t *testing.T) {
	repo := mock_monetization_usecase.NewMockPaymentRepository(t)
	p := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, p)
	current := order(models.StatusProcessing)
	current.Provider, current.CreatedAt = "yookassa", time.Now().Add(-time.Hour)
	final := *current
	final.ProviderPaymentID, final.ConfirmationURL = ptr("provider-payment"), ptr("https://example.test/confirm")
	repo.EXPECT().GetProcessingOrders(mock.Anything, 1).Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: "yookassa"}}, nil).Once()
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Times(2)
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(&final, nil).Times(2)
	p.EXPECT().Name().Return("yookassa").Times(2)
	repo.EXPECT().StartPayment(mock.Anything, orderID).Return(current, true, nil).Once()
	res := webhookResult(paymentprovider.StatusPending)
	res.ConfirmationURL = *final.ConfirmationURL
	p.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(res, nil).Once()
	p.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(res, nil).Once()
	repo.EXPECT().RecordPendingPayment(mock.Anything, orderID, res.ExternalID, res.ProviderStatus, final.ConfirmationURL).Return(nil).Times(2)
	count, err := uc.ReconcileProcessingOrders(context.Background(), 1)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestPaymentUsecase_ReconcileContinuesAfterTemporaryFailure(t *testing.T) {
	uc, _, payments, p, _ := newUsecase(t)
	secondID := uuid.New()
	first, second := order(models.StatusProcessing), order(models.StatusProcessing)
	first.Provider, first.ProviderPaymentID = "yookassa", ptr("first")
	second.ID, second.Provider, second.ProviderPaymentID = secondID, "yookassa", ptr("second")
	payments.EXPECT().GetProcessingOrders(mock.Anything, 2).Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: "yookassa"}, {OrderID: secondID, Provider: "yookassa"}}, nil).Once()
	p.EXPECT().Name().Return("yookassa").Twice()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(first, nil).Once()
	p.EXPECT().GetPaymentStatus(mock.Anything, "first").Return(&paymentprovider.ChargeResult{}, context.DeadlineExceeded).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, secondID).Return(second, nil).Times(2)
	res := webhookResult(paymentprovider.StatusSucceeded)
	res.PaymentOrderID, res.ExternalID = secondID, "second"
	p.EXPECT().GetPaymentStatus(mock.Anything, "second").Return(res, nil).Once()
	payments.EXPECT().ApplyPaymentWebhook(mock.Anything, mock.MatchedBy(func(e dto.VerifiedPaymentWebhook) bool { return e.Payment.OrderID == secondID })).Return(nil).Once()
	count, err := uc.ReconcileProcessingOrders(context.Background(), 2)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, 1, count)
}

func TestPaymentUsecase_ReconcileSubscriptionLifecycle(t *testing.T) {
	for _, status := range []paymentprovider.ChargeStatus{
		paymentprovider.ChargePending, paymentprovider.ChargeSucceeded,
		paymentprovider.ChargeCanceled, paymentprovider.ChargeNotFound,
	} {
		t.Run(string(status), func(t *testing.T) {
			uc, repo, payments, provider, identity := newUsecase(t)
			authorID := uuid.New()
			current := order(models.StatusProcessing)
			current.Purpose = models.PurposeSubscriptionPeriod
			current.ProviderPaymentID = ptr("provider-payment")
			payments.EXPECT().GetProcessingOrders(mock.Anything, 10).
				Return([]dto.PaymentOrderToReconcile{{OrderID: orderID, Provider: current.Provider}}, nil).Once()
			payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
			provider.EXPECT().Name().Return(current.Provider).Once()
			res := webhookResult(string(status))
			res.Status = status
			provider.EXPECT().GetPaymentStatus(mock.Anything, "provider-payment").Return(res, nil).Once()
			switch status {
			case paymentprovider.ChargeSucceeded, paymentprovider.ChargeCanceled:
				if status == paymentprovider.ChargeSucceeded {
					repo.EXPECT().GetSubscriptionAuthorByPayment(mock.Anything, orderID).Return(authorID, nil).Once()
					identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
						Return(activeIdentityAuthor(authorID), nil).Once()
				}
				payments.EXPECT().ApplyPaymentWebhook(mock.Anything, mock.MatchedBy(func(e dto.VerifiedPaymentWebhook) bool {
					return e.Provider == current.Provider && e.Payment.OrderID == orderID &&
						e.Payment.ProviderStatus == string(status)
				})).Return(nil).Once()
			case paymentprovider.ChargeNotFound:
				res.ExternalID = ""
				payments.EXPECT().FailPayment(mock.Anything, orderID, string(status), "payment not found by provider").Return(nil).Once()
				repo.EXPECT().FailSubscriptionPurchase(mock.Anything, orderID).Return(nil).Once()
			}
			count, err := uc.ReconcileProcessingOrders(context.Background(), 10)
			require.NoError(t, err)
			if status == paymentprovider.ChargePending {
				require.Zero(t, count)
			} else {
				require.Equal(t, 1, count)
			}
		})
	}
}
