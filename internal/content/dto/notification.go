package dto

import "github.com/google/uuid"

type NotificationPost struct {
	ID               uuid.UUID
	Title            string
	Locked           bool
	RequiredTierName *string
}
