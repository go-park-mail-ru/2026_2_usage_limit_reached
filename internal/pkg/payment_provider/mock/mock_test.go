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
