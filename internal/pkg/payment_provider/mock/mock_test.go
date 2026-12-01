package providermock

import (
	"context"
	"testing"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestGetPaymentStatusReturnsNotFoundForUnknownAttempt(t *testing.T) {
	mockProvider := NewMockProvider()

	result, err := mockProvider.GetPaymentStatus(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Equal(t, provider.ChargeNotFound, result.Status)
}
