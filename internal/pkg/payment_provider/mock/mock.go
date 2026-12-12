package providermock

import (
	"context"
	"sync"
	"time"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
)

type MockProvider struct {
	name     string
	mu       sync.RWMutex
	payments map[string]provider.ChargeResult
}

func NewMockProvider() *MockProvider {
	return &MockProvider{
		name:     "mock",
		payments: make(map[string]provider.ChargeResult),
	}
}

func (m *MockProvider) Charge(_ context.Context, req provider.ChargeRequest) (*provider.ChargeResult, error) {
	result := provider.ChargeResult{
		Status:      provider.ChargeSucceeded,
		ExternalID:  "mock_" + req.PaymentOrderID.String(),
		AmountMinor: req.AmountMinor,
		Currency:    req.Currency,
		CompletedAt: time.Now().UTC().Truncate(time.Microsecond),
	}

	m.mu.Lock()
	m.payments[result.ExternalID] = result
	m.mu.Unlock()

	return &result, nil
}

func (m *MockProvider) GetPaymentStatus(_ context.Context, providerPaymentID string) (*provider.ChargeResult, error) {
	m.mu.RLock()
	result, ok := m.payments[providerPaymentID]
	m.mu.RUnlock()

	if !ok {
		return &provider.ChargeResult{Status: provider.ChargeNotFound}, nil
	}

	return &result, nil
}

func (m *MockProvider) Name() string {
	return m.name
}
