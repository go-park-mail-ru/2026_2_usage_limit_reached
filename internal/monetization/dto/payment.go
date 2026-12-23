package dto

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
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

//easyjson:json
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
}

type CreateDonationWithPayment struct {
	SavePaymentMethod bool
	DonorID           uuid.UUID
	PostID            *uuid.UUID
	AuthorID          uuid.UUID
	RequestKey        string
	Message           *string
	IsAnonymous       bool
	AmountMinor       int64
	Currency          string
	Provider          string
	PaymentMethodID   *uuid.UUID
	ExpiresAt         *time.Time
}

type CreateSubscriptionWithPayment struct {
	ReaderUsername         string
	ReaderNickname         string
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

type SubscriptionRenewal struct {
	Paid           bool
	OrderID        uuid.UUID
	SubscriptionID uuid.UUID
	AuthorID       uuid.UUID
}

type VerifiedPaymentWebhook struct {
	Provider                      string
	EventKind                     string
	Payment                       PaymentToComplete
	ConfirmationURL               *string
	FailureReason                 string
	SubscriptionAuthorUnavailable bool
}

//easyjson:json
type YooKassaWebhook struct {
	Type   string                `json:"type"`
	Event  string                `json:"event"`
	Object YooKassaWebhookObject `json:"object"`
}

//easyjson:json
type YooKassaWebhookObject struct {
	ID string `json:"id"`
}

func (r YooKassaWebhook) Validate(v *validator.Validator) error {
	var errs []error
	if !v.IsValidWebhookType(r.Type) {
		errs = append(errs, fmt.Errorf("invalid webhook type"))
	}
	if !v.IsValidWebhookEvent(r.Event) {
		errs = append(errs, fmt.Errorf("invalid webhook event"))
	}
	if !v.IsValidWebhookPaymentID(r.Object.ID) {
		errs = append(errs, fmt.Errorf("invalid webhook payment id"))
	}
	if len(errs) != 0 {
		return errors.Join(append(errs, validator.ErrValidation)...)
	}
	return nil
}

type RefundUpdate struct {
	RefundID          uuid.UUID
	Provider          string
	ExternalRefundID  string
	ProviderPaymentID string
	AmountMinor       int64
	Currency          string
	ProviderStatus    string
	FailureReason     string
	Confirmed         bool
}
