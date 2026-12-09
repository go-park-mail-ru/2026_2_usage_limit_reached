package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrPaymentMethodNotFound   = errors.New("payment method not found")
	ErrPaymentMethodValidation = errors.New("payment method validation error")
	ErrPaymentMethodConflict   = errors.New("payment method conflicts with an existing method")
)

type PaymentMethod struct {
	ID               uuid.UUID
	UserID           uuid.UUID
	Provider         string
	ProviderMethodID string
	MethodType       string
	Title            *string
	CardFirst6       *string
	CardLast4        *string
	CardType         *string
	CardExpiryMonth  *int16
	CardExpiryYear   *int16
	IsDefault        bool
	DisabledAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}
