package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidAuthorID = errors.New("invalid author id")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrPostNotFound    = errors.New("post not found")
	ErrPostConflict    = errors.New("post was already updated")
	ErrPostValidation  = errors.New("invalid post fields")
)

type Post struct {
	ID           uuid.UUID
	AuthorID     uuid.UUID
	Title        string
	Body         string
	SearchText   string
	Status       string
	PublishedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Attachments  []uuid.UUID
	CoverMediaID *uuid.UUID
	CoverSet     bool
}
