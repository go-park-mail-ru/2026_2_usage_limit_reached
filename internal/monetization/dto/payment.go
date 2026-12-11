package dto

import (
	"time"

	"github.com/google/uuid"
)

type PaymentToComplete struct {
	OrderID            uuid.UUID
	ProviderPaymentID  string
	ChargedAmountMinor int64
	ChargedCurrency    string
	ProviderStatus     string
	CompletedAt        time.Time
	PaymentMethod      *PaymentMethodInfo
}

type PaymentOrderToReconcile struct {
	OrderID           uuid.UUID
	Provider          string
	ProviderPaymentID string
}

type PaymentResult struct {
	PaymentOrderID  uuid.UUID `json:"payment_order_id"`
	Status          string    `json:"status"`
	ConfirmationURL *string   `json:"confirmation_url,omitempty"`
}

type SubscriptionPurchaseResult struct {
	PaymentOrderID      uuid.UUID
	Status              string
	ConfirmationURL     *string
	CurrentSubscription *CurrentSubscription
}

type PaymentMethodInfo struct {
	Saved            bool
	ProviderMethodID string
	MethodType       string
	Title            *string
	CardFirst6       *string
	CardLast4        *string
	CardType         *string
	CardExpiryMonth  *int16
	CardExpiryYear   *int16
}

type SubscriptionPaymentMethod struct {
	OrderID       uuid.UUID
	UserID        uuid.UUID
	Provider      string
	PaymentMethod *PaymentMethodInfo
}

type CreateDonationWithPayment struct {
	DonorID         uuid.UUID
	AuthorID        uuid.UUID
	RequestKey      string
	Message         *string
	IsAnonymous     bool
	AmountMinor     int64
	Currency        string
	Provider        string
	PaymentMethodID *uuid.UUID
	ExpiresAt       *time.Time
}

type CreateSubscriptionWithPayment struct {
	ReaderID               uuid.UUID
	AuthorID               uuid.UUID
	Action                 string
	TierID                 uuid.UUID
	ExpectedSubscriptionID *uuid.UUID
	ExpectedCurrentTierID  *uuid.UUID
	ExpectedPriceMinor     int64
	PostID                 *uuid.UUID
	RequestKey             string
	Provider               string
	PaymentMethodID        *uuid.UUID
	SavePaymentMethod      bool
	ExpiresAt              *time.Time
}

type CreatePaymentOrder struct {
	PayerID             uuid.UUID
	RequestKey          string
	Purpose             string
	Origin              string
	ExpectedAmountMinor int64
	Currency            string
	Provider            string
	PaymentMethodID     *uuid.UUID
	SavePaymentMethod   bool
	ExpiresAt           *time.Time
}
