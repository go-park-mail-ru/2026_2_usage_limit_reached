package dto

import (
	"errors"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
)

var (
	ErrInsufficientBalance  = errors.New("insufficient author balance")
	ErrPayoutMethodRequired = errors.New("payout method is required")
)

//easyjson:json
type BindPayoutMethodRequest struct {
	PayoutToken string `json:"payout_token"`
	Last4       string `json:"last4"`
	CardType    string `json:"card_type"`
	Consent     bool   `json:"consent"`
}

func (r BindPayoutMethodRequest) Validate(v *validator.Validator) error {
	if !r.Consent ||
		!v.IsValidPayoutToken(r.PayoutToken) ||
		!v.IsValidPayoutCardLast4(r.Last4) ||
		!v.IsValidPayoutCardType(r.CardType) {
		return validator.ErrValidation
	}
	return nil
}

//easyjson:json
type AuthorBalance struct {
	AvailableMinor int64  `json:"available_minor"`
	WithdrawnMinor int64  `json:"withdrawn_minor"`
	Currency       string `json:"currency"`
}

//easyjson:json
type CreatePayoutRequest struct {
	AmountMinor int64     `json:"amount_minor"`
	RequestKey  uuid.UUID `json:"request_key"`
}

func (r CreatePayoutRequest) Validate(v *validator.Validator) error {
	if r.RequestKey == uuid.Nil || !v.IsValidPayoutAmount(r.AmountMinor) {
		return validator.ErrValidation
	}
	return nil
}

//easyjson:json
type PayoutSettings struct {
	MinWithdrawalMinor        int64      `json:"min_withdrawal_minor"`
	MaxWithdrawalMinor        int64      `json:"max_withdrawal_minor"`
	MinSubscriptionPriceMinor int64      `json:"min_subscription_price_minor"`
	AccountID                 string     `json:"account_id,omitempty"`
	MethodReady               bool       `json:"method_ready"`
	Last4                     *string    `json:"last4,omitempty"`
	CardType                  *string    `json:"card_type,omitempty"`
	ConsentAt                 *time.Time `json:"consent_at,omitempty"`
	CommissionBPS             int        `json:"commission_bps"`
	MinPaymentMinor           int64      `json:"min_payment_minor"`
}

//easyjson:json
type PayoutResponse struct {
	ID uuid.UUID `json:"id"`

	AmountMinor   int64      `json:"amount_minor"`
	Currency      string     `json:"currency"`
	Status        string     `json:"status"`
	FailureReason *string    `json:"failure_reason,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
}

//easyjson:json
type PayoutListResponse struct {
	Items []*PayoutResponse `json:"items"`
}

type PayoutUpdate struct {
	OrderID        uuid.UUID
	ExternalID     string
	GatewayID      string
	AmountMinor    int64
	Currency       string
	ProviderStatus string
	CompletedAt    *time.Time
	FailureReason  string
	Confirmed      bool
}
