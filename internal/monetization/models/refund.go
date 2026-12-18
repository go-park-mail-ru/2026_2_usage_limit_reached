package models

import (
	"github.com/google/uuid"
	"time"
)

type RefundStatus string

const (
	RefundPending    RefundStatus = "pending"
	RefundProcessing RefundStatus = "processing"
	RefundSucceeded  RefundStatus = "succeeded"
	RefundFailed     RefundStatus = "failed"
)

type Refund struct {
	ID                  uuid.UUID
	PaymentOrderID      uuid.UUID
	Provider            string
	ProviderPaymentID   string
	ExternalRefundID    *string
	AmountMinor         int64
	Currency            string
	Reason              string
	Status              RefundStatus
	ProviderStatus      string
	ProcessingStartedAt *time.Time
}
