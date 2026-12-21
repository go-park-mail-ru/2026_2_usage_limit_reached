package publication

import "github.com/google/uuid"

type AudienceRecipient struct {
	RecipientID             uuid.UUID
	AccessibleAtPublication bool
}
