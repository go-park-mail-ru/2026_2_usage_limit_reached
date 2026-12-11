package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrPaymentOrderNotFound     = errors.New("payment order not found")
	ErrPaymentOrderValidation   = errors.New("payment order validation error")
	ErrPaymentOperationConflict = errors.New("provider payment operation conflicts with order")
	ErrForbiddenUpdate          = errors.New("payment order update forbidden")
)

type PaymentOrderPurpose string

const (
	PurposeDonation           PaymentOrderPurpose = "donation"
	PurposeSubscriptionPeriod PaymentOrderPurpose = "subscription_period"
)

type PaymentOrderOrigin string

const (
	OriginManual      PaymentOrderOrigin = "manual"
	OriginAutoRenewal PaymentOrderOrigin = "auto_renewal"
)

type PaymentOrderStatus string

const (
	StatusPending    PaymentOrderStatus = "pending"
	StatusProcessing PaymentOrderStatus = "processing"
	StatusPaid       PaymentOrderStatus = "paid"
	StatusFailed     PaymentOrderStatus = "failed"
	StatusCanceled   PaymentOrderStatus = "canceled"
)

type PaymentProviderStatus string

const (
	PaymentProviderMock                           = "mock"
	ProviderStatusCreated   PaymentProviderStatus = "created"
	ProviderStatusSucceeded PaymentProviderStatus = "succeeded"
	ProviderStatusCanceled  PaymentProviderStatus = "canceled"
)

type PaymentOrder struct {
	ID                  uuid.UUID
	PayerID             uuid.UUID
	RequestKey          string
	Purpose             PaymentOrderPurpose
	Origin              PaymentOrderOrigin
	ExpectedAmountMinor int64
	Currency            string
	Status              PaymentOrderStatus
	Provider            string
	ProviderPaymentID   *string
	ProviderStatus      PaymentProviderStatus
	ChargedAmountMinor  *int64
	ChargedCurrency     *string
	FailureReason       *string
	CompletedAt         *time.Time
	ConfirmationURL     *string
	SavePaymentMethod   bool
	PaymentMethodID     *uuid.UUID
	ExpiresAt           *time.Time
	PaidAt              *time.Time
	CanceledAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}
