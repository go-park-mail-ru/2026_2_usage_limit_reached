package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentsusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	mock_payments_usecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase/mock_monetization_usecase"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/mock_pkg_payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func newPaymentUsecase(
	t *testing.T,
	repo *mock_payments_usecase.MockPaymentRepository,
	provider *mock_pkg_payment_provider.MockProvider,
) *paymentsusecase.MonetizationUsecase {
	return paymentsusecase.New(
		mock_payments_usecase.NewMockMonetizationRepository(t),
		repo,
		provider,
		mock_payments_usecase.NewMockIdentityClient(t),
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

func expectPendingOrder(repo *mock_payments_usecase.MockPaymentRepository, status models.PaymentOrderStatus) {
	repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(status), nil).Once()
}

func TestPaymentUsecase_Pay(t *testing.T) {
	repoErr := errors.New("db down")
	chargeErr := errors.New("provider unavailable")
	completedAt := time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		saveMethod     bool
		mockBehavior   func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider)
		expectedStatus models.PaymentOrderStatus
		expectedErr    error
	}{
		{
			name: "Non-pending order is returned without charge",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, _ *mock_pkg_payment_provider.MockProvider) {
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusPaid), nil).Once()
			},
			expectedStatus: models.StatusPaid,
		},
		{
			name: "Order lookup error is mapped",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, _ *mock_pkg_payment_provider.MockProvider) {
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(nil, models.ErrPaymentOrderNotFound).Once()
			},
			expectedErr: paymentsusecase.ErrNotFound,
		},
		{
			name: "Unsupported provider is rejected",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				current := order(models.StatusPending)
				current.Provider = "other"
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(current, nil).Once()
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			},
			expectedErr: paymentsusecase.ErrValidation,
		},
		{
			name: "Payment start error is mapped",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).Return(nil, false, repoErr).Once()
			},
			expectedErr: repoErr,
		},
		{
			name: "Expired pending order is not charged",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusPending), false, nil).Once()
			},
			expectedStatus: models.StatusPending,
		},
		{
			name: "Provider charge error leaves order processing",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(paymentprovider.ChargeResult{}, chargeErr).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
			},
			expectedStatus: models.StatusProcessing,
			expectedErr:    chargeErr,
		},
		{
			name:       "Explicit save method choice reaches provider",
			saveMethod: true,
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).
					Return(paymentprovider.ChargeResult{
						Status:      paymentprovider.ChargePending,
						ExternalID:  "provider-payment-1",
						AmountMinor: amountMinor,
						Currency:    currency,
					}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().RecordPendingPayment(
					mock.Anything, orderID, "provider-payment-1", string(paymentprovider.ChargePending),
				).Return(nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusProcessing), nil).Once()
			},
			expectedStatus: models.StatusProcessing,
		},
		{
			name:       "Successful charge completes payment and returns final order state",
			saveMethod: true,
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				details := json.RawMessage(`{"title":"Card *4477","card":{"last4":"4477"}}`)
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(paymentprovider.ChargeResult{
					Status:        paymentprovider.ChargeSucceeded,
					ExternalID:    "provider-payment-2",
					AmountMinor:   amountMinor,
					Currency:      currency,
					CompletedAt:   completedAt,
					PaymentMethod: &paymentprovider.SavedPaymentMethod{Saved: true, ID: "saved-method", Type: "bank_card", Details: details},
				}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().CompleteSuccessfulPayment(mock.Anything, mock.MatchedBy(func(payment dto.PaymentToComplete) bool {
					return payment.OrderID == orderID &&
						payment.ProviderPaymentID == "provider-payment-2" &&
						payment.ChargedAmountMinor == amountMinor &&
						payment.ChargedCurrency == currency &&
						payment.ProviderStatus == string(paymentprovider.ChargeSucceeded) &&
						payment.CompletedAt.Equal(completedAt) &&
						payment.PaymentMethod != nil && payment.PaymentMethod.Saved &&
						payment.PaymentMethod.ProviderMethodID == "saved-method" &&
						string(payment.PaymentMethod.Details) == string(details)
				})).Return(false, nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusPaid), nil).Once()
			},
			expectedStatus: models.StatusPaid,
		},
		{
			name: "Failed charge fails order and returns final status",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(paymentprovider.ChargeResult{
					Status:        paymentprovider.ChargeFailed,
					FailureReason: "insufficient funds",
				}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
				repo.EXPECT().FailPayment(
					mock.Anything, orderID, string(paymentprovider.ChargeFailed), "insufficient funds",
				).Return(nil).Once()
				repo.EXPECT().GetOrderByID(mock.Anything, orderID).
					Return(order(models.StatusFailed), nil).Once()
			},
			expectedStatus: models.StatusFailed,
		},
		{
			name: "Provider failure reason defaults when missing",
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}, nil).Once()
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
			mockBehavior: func(repo *mock_payments_usecase.MockPaymentRepository, provider *mock_pkg_payment_provider.MockProvider) {
				expectPendingOrder(repo, models.StatusPending)
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
				provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).
					Return(paymentprovider.ChargeResult{Status: "unknown"}, nil).Once()
				repo.EXPECT().StartPayment(mock.Anything, orderID).
					Return(order(models.StatusProcessing), true, nil).Once()
			},
			expectedStatus: models.PaymentOrderStatus(""),
			expectedErr:    errors.New(`unknown provider charge status "unknown"`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := mock_payments_usecase.NewMockPaymentRepository(t)
			provider := mock_pkg_payment_provider.NewMockProvider(t)
			tt.mockBehavior(repo, provider)

			uc := newPaymentUsecase(t, repo, provider)
			status, err := uc.Pay(context.Background(), orderID, tt.saveMethod)

			require.Equal(t, string(tt.expectedStatus), status)
			if tt.expectedErr != nil {
				if tt.name == "Unknown provider status is returned as error" {
					require.EqualError(t, err, tt.expectedErr.Error())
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
	repo := mock_payments_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)

	repo.EXPECT().GetProcessingOrders(mock.Anything, 25).
		Return([]dto.PaymentOrderToReconcile{{
			OrderID:           orderID,
			Provider:          models.PaymentProviderMock,
			ProviderPaymentID: "external-payment",
		}}, nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
	provider.EXPECT().GetPaymentStatus(mock.Anything, "external-payment").
		Return(paymentprovider.ChargeResult{Status: paymentprovider.ChargeNotFound}, nil).Once()
	repo.EXPECT().FailPayment(
		mock.Anything, orderID, string(paymentprovider.ChargeNotFound), "payment not found by provider",
	).Return(nil).Once()

	reconciled, err := uc.ReconcileProcessingOrders(context.Background(), 25)

	require.NoError(t, err)
	require.Equal(t, 1, reconciled)
}

func TestPaymentUsecase_CancelExpiredOrders(t *testing.T) {
	const limit = 25
	const processingTimeout = 10 * time.Minute

	repo := mock_payments_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	repo.EXPECT().CancelExpiredOrders(mock.Anything, limit, processingTimeout).Return(3, nil).Once()
	uc := newPaymentUsecase(t, repo, provider)

	count, err := uc.CancelExpiredOrders(context.Background(), limit, processingTimeout)

	require.NoError(t, err)
	require.Equal(t, 3, count)
}

func TestPaymentUsecase_Pay_RejectsEmptyOrderID(t *testing.T) {
	repo := mock_payments_usecase.NewMockPaymentRepository(t)
	provider := mock_pkg_payment_provider.NewMockProvider(t)
	uc := newPaymentUsecase(t, repo, provider)

	status, err := uc.Pay(context.Background(), uuid.Nil, false)

	require.Empty(t, status)
	require.ErrorIs(t, err, paymentsusecase.ErrValidation)
}
