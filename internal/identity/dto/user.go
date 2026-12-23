package dto

import (
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/google/uuid"
)

type CreateUserRequest struct {
	Email        string
	Username     string
	Nickname     string
	PasswordHash string
}

type UserInfo struct {
	ID              uuid.UUID
	Email           string
	Username        string
	Nickname        string
	AvatarURL       *string
	Status          string
	AuthorCreatedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func IsActiveStatus(status string) bool {
	return models.IsActiveStatus(status)
}

func (u UserInfo) IsActive() bool {
	return IsActiveStatus(u.Status)
}

type UserCredentials struct {
	UserInfo
	PasswordHash string
}

func ToUserInfo(user *models.User, avatarURL *string) *UserInfo {
	if user == nil {
		return nil
	}

	return &UserInfo{
		AuthorCreatedAt: user.AuthorCreatedAt,
		ID:              user.ID,
		Email:           user.Email,
		Username:        user.Username,
		Nickname:        user.Nickname,
		AvatarURL:       avatarURL,
		Status:          user.Status,
		CreatedAt:       user.CreatedAt,
		UpdatedAt:       user.UpdatedAt,
	}
}

func ToUserCredentials(user *models.User, avatarURL *string) *UserCredentials {
	if user == nil {
		return nil
	}

	return &UserCredentials{
		UserInfo:     *ToUserInfo(user, avatarURL),
		PasswordHash: user.PasswordHash,
	}
}
