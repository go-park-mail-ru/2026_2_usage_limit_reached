package identity

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrUserNotFound    = errors.New("user not found")
	ErrInvalidUsername = errors.New("invalid username")
)

type UserInfo struct {
	AuthorCreatedAt *time.Time
	ID              uuid.UUID
	Username        string
	Nickname        string
	AvatarURL       string
	CreatedAt       *time.Time
	Status          string
}
