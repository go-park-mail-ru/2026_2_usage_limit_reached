package providermock

import (
	"context"
	"errors"
	"sync"
	"time"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

type MockProvider struct {
	name     string
	mu       sync.RWMutex
	payments map[string]provider.ChargeResult
	refunds  map[string]provider.RefundResult
}

func NewMockProvider() *MockProvider {
	return &MockProvider{
		name:     "mock",
		payments: make(map[string]provider.ChargeResult),
		refunds:  make(map[string]provider.RefundResult),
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

func (m *MockProvider) CreateRefund(_ context.Context, req provider.RefundRequest) (*provider.RefundResult, error) {
	if req.RefundID == uuid.Nil || req.AmountMinor <= 0 || req.Currency != "RUB" || req.ProviderPaymentID == "" {
		return nil, errors.New("invalid mock refund")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := "mock_refund_" + req.RefundID.String()
	if previous, ok := m.refunds[id]; ok {
		if previous.ProviderPaymentID != req.ProviderPaymentID || previous.AmountMinor != req.AmountMinor || previous.Currency != req.Currency {
			return nil, errors.New("refund idempotency parameters changed")
		}
		return &previous, nil
	}
	result := provider.RefundResult{RefundID: req.RefundID, ExternalID: id, ProviderPaymentID: req.ProviderPaymentID, AmountMinor: req.AmountMinor, Currency: req.Currency, ProviderStatus: provider.StatusSucceeded}
	m.refunds[id] = result
	return &result, nil
}

func (m *MockProvider) GetRefundStatus(_ context.Context, refundID string) (*provider.RefundResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if result, ok := m.refunds[refundID]; ok {
		return &result, nil
	}
	return &provider.RefundResult{ProviderStatus: provider.StatusNotFound}, nil
}

func (m *MockProvider) FindRefund(ctx context.Context, req provider.RefundRequest, _ time.Time, _ int) (*provider.RefundResult, error) {
	return m.GetRefundStatus(ctx, "mock_refund_"+req.RefundID.String())
}
