package paymentprovider

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type ChargeStatus string

const (
	ChargePending   ChargeStatus = "pending"
	ChargeSucceeded ChargeStatus = "succeeded"
	ChargeFailed    ChargeStatus = "failed"
	ChargeNotFound  ChargeStatus = "not_found"
)

type ChargeRequest struct {
	PaymentOrderID    uuid.UUID
	AmountMinor       int64
	Currency          string
	ProviderMethodID  *string
	SavePaymentMethod bool
}

type ChargeResult struct {
	Status        ChargeStatus
	ExternalID    string
	AmountMinor   int64
	Currency      string
	FailureReason string
	CompletedAt   time.Time
	PaymentMethod *SavedPaymentMethod
}

type SavedPaymentMethod struct {
	Saved           bool
	ID              string
	Type            string
	Title           *string
	CardFirst6      *string
	CardLast4       *string
	CardType        *string
	CardExpiryMonth *int16
	CardExpiryYear  *int16
}

type Provider interface {
	Name() string
	Charge(ctx context.Context, req ChargeRequest) (ChargeResult, error)
	GetPaymentStatus(ctx context.Context, providerPaymentID string) (ChargeResult, error)
}
