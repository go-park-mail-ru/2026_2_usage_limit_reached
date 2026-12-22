package publication

import (
	"time"

	"github.com/google/uuid"
)

type ResolvePublicationAudienceRequest struct {
	AuthorID       uuid.UUID
	PublishedAt    time.Time
	RequiredTierID *uuid.UUID
}

type AudienceRecipient struct {
	RecipientID             uuid.UUID
	AccessibleAtPublication bool
}

const AudienceBatchSize = 1000
