package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidAuthorID       = errors.New("invalid author id")
	ErrUnauthorized          = errors.New("unauthorized")
	ErrPostNotFound          = errors.New("post not found")
	ErrPostConflict          = errors.New("post was already updated")
	ErrPostValidation        = errors.New("invalid post fields")
	ErrInvalidMinTier        = errors.New("invalid min tier")
	ErrInvalidAccessSchedule = errors.New("invalid access schedule")
	ErrInvalidPublicationEnd = errors.New("invalid publication end")
	ErrPostTierArchived      = errors.New("post tier archived")
)

type Post struct {
	ID           uuid.UUID
	AuthorID     uuid.UUID
	Title        string
	Body         string
	SearchText   string
	Status       string
	Access       PostAccess
	PublishedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Attachments  []uuid.UUID
	CoverMediaID *uuid.UUID
	CoverSet     bool
}

type Publication struct {
	EventID        uuid.UUID
	PublishedAt    time.Time
	RequiredTierID *uuid.UUID
}

type NotificationPostCandidate struct {
	ID             uuid.UUID
	Title          string
	AuthorID       uuid.UUID
	Status         string
	Live           bool
	RequiredTierID *uuid.UUID
}

type AccessStage struct {
	StartsAt  time.Time
	MinTierID *uuid.UUID
}

type PostAccess struct {
	MinTierID         *uuid.UUID
	Schedule          []AccessStage
	PublicationEndsAt *time.Time
}

func (a PostAccess) HasStage(startsAt time.Time, tierID uuid.UUID) bool {
	for _, s := range a.Schedule {
		if s.StartsAt.Equal(startsAt) && s.MinTierID != nil && *s.MinTierID == tierID {
			return true
		}
	}

	return false
}
