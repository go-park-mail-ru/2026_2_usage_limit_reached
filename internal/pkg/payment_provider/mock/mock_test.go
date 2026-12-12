package providermock

import (
	"context"
	"testing"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestGetPaymentStatusReturnsNotFoundForUnknownOrder(t *testing.T) {
	mockProvider := NewMockProvider()

	result, err := mockProvider.GetPaymentStatus(context.Background(), "unknown")

	require.NoError(t, err)
	require.Equal(t, provider.ChargeNotFound, result.Status)
}

func TestChargeStoresPaymentByProviderPaymentID(t *testing.T) {
	mockProvider := NewMockProvider()
	orderID := uuid.New()

	charged, err := mockProvider.Charge(context.Background(), provider.ChargeRequest{
		PaymentOrderID: orderID,
		AmountMinor:    1500,
		Currency:       "RUB",
	})
	require.NoError(t, err)
	require.False(t, charged.CompletedAt.IsZero())

	reconciled, err := mockProvider.GetPaymentStatus(context.Background(), charged.ExternalID)
	require.NoError(t, err)
	require.Equal(t, charged, reconciled)
}

func TestMockRefundIdempotence(t *testing.T) {
	p := NewMockProvider()
	req := provider.RefundRequest{RefundID: uuid.New(), ProviderPaymentID: "mock_payment", AmountMinor: 15000, Currency: "RUB"}
	first, err := p.CreateRefund(context.Background(), req)
	require.NoError(t, err)
	second, err := p.CreateRefund(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, first, second)
	checked, err := p.GetRefundStatus(context.Background(), first.ExternalID)
	require.NoError(t, err)
	require.Equal(t, provider.StatusSucceeded, checked.ProviderStatus)
	req.AmountMinor++
	changed, err := p.CreateRefund(context.Background(), req)
	require.Error(t, err)
	require.Nil(t, changed)
	missing, err := p.GetRefundStatus(context.Background(), "unknown")
	require.NoError(t, err)
	require.Equal(t, provider.StatusNotFound, missing.ProviderStatus)
}
