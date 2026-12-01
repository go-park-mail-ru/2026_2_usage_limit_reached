package monetization

import (
	"errors"

	"github.com/google/uuid"
)

const (
	TierStatusArchived = "archived"
)

var (
	ErrUnavailable        = errors.New("monetization service unavailable")
	ErrInvalidRequest     = errors.New("invalid monetization request")
	ErrEmptyCheckAccess   = errors.New("monetization returned empty check access response")
	ErrEmptyValidateTiers = errors.New("monetization returned empty validate tiers response")
)

type AccessQuery struct {
	PostID         uuid.UUID
	AuthorID       uuid.UUID
	RequiredTierID uuid.UUID
}

type AccessDecision struct {
	Allowed     bool
	Restriction *AccessRestriction
}

type AccessRestriction struct {
	Reason                    string
	RequiredTier              SubscriptionTierReference
	CurrentTier               *SubscriptionTierReference
	LowestAvailablePriceMinor int64
	Currency                  string
}

type SubscriptionTierReference struct {
	ID     uuid.UUID
	Name   string
	Status string
}

type TierValidation struct {
	TierID          uuid.UUID
	BelongsToAuthor bool
	Status          string
}
