package models

import (
	"time"

	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
)

const (
	PayoutPending    = payoutprovider.StatusPending
	PayoutProcessing = "processing"
	PayoutSucceeded  = payoutprovider.StatusSucceeded
	PayoutCanceled   = payoutprovider.StatusCanceled
)

type PayoutMethod struct {
	Token     *string `json:"-"`
	GatewayID *string
	Last4     *string
	CardType  *string
	ConsentAt *time.Time
}

type PayoutOrder struct {
	ID                  uuid.UUID
	RequestKey          *uuid.UUID
	AuthorID            uuid.UUID
	GatewayID           string
	Token               *string `json:"-"`
	AmountMinor         int64
	Currency            string
	Status              string
	ProviderStatus      string
	ProviderPayoutID    *string
	ProcessingStartedAt *time.Time
	CompletedAt         *time.Time
	FailureReason       *string
	CreatedAt           time.Time
}
