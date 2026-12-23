package monetization

import "github.com/google/uuid"

const (
	SubscriberJoinedType = "subscriber_joined"
	DonationReceivedType = "donation_received"
)

//easyjson:json
type SubscriberJoined struct {
	ReaderID uuid.UUID `json:"reader_id"`
	AuthorID uuid.UUID `json:"author_id"`
	TierName string    `json:"tier_name"`
}

//easyjson:json
type DonationReceived struct {
	AuthorID    uuid.UUID  `json:"author_id"`
	DonorID     *uuid.UUID `json:"donor_id,omitempty"`
	IsAnonymous bool       `json:"is_anonymous"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
}

func (SubscriberJoined) EventType() string { return SubscriberJoinedType }

func (DonationReceived) EventType() string { return DonationReceivedType }
