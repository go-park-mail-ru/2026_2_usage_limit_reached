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
	ID          uuid.UUID
	AuthorID    uuid.UUID
	Title       string
	Body        string
	SearchText  string
	Status      string
	Access      PostAccess
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// Attachments — id медиа из маркеров body в порядке следования.
	// Порядок элементов задаёт position связок post_block.
	Attachments  []uuid.UUID
	CoverMediaID *uuid.UUID
	CoverSet     bool
}

type AccessStage struct {
	StartsAt  time.Time
	MinTierID *uuid.UUID // nil = для всех
}

type PostAccess struct {
	MinTierID         *uuid.UUID
	Schedule          []AccessStage // отсортировано по StartsAt
	PublicationEndsAt *time.Time
}

// HasStage сообщает, есть ли в расписании этап с тем же началом и тем же уровнем.
func (a PostAccess) HasStage(startsAt time.Time, tierID uuid.UUID) bool {
	for _, s := range a.Schedule {
		if s.StartsAt.Equal(startsAt) && s.MinTierID != nil && *s.MinTierID == tierID {
			return true
		}
	}

	return false
}
