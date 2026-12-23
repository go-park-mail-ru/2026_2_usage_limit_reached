package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
)

var ErrInvalidSettings = errors.New("invalid notification settings")

type SettingsRepository interface {
	GetSettings(context.Context, uuid.UUID) (*models.Settings, error)
	SaveSettings(context.Context, uuid.UUID, *models.Settings) error
}

func (u *Usecase) GetSettings(ctx context.Context, recipientID uuid.UUID) (*dto.SettingsResponse, error) {
	if recipientID == uuid.Nil {
		return nil, fmt.Errorf("get settings: %w: empty recipient", ErrInvalidSettings)
	}

	settings, err := u.settings.GetSettings(ctx, recipientID)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		return nil, fmt.Errorf("get settings: repository returned nil settings")
	}

	return dto.ToSettingsResponse(settings), nil
}

func (u *Usecase) SaveSettings(ctx context.Context, recipientID uuid.UUID, request dto.SettingsRequest) (*dto.SettingsResponse, error) {
	if recipientID == uuid.Nil {
		return nil, fmt.Errorf("save settings: %w", ErrInvalidSettings)
	}

	settings := &models.Settings{
		NewPostsEnabled:       *request.NewPosts.Enabled,
		NewPostsScope:         models.NewPostsScope(*request.NewPosts.Scope),
		CommentsEnabled:       *request.Comments.Enabled,
		CommentsOnMyPosts:     *request.Comments.OnMyPosts,
		CommentsRepliesToMe:   *request.Comments.RepliesToMe,
		LikesOnMyPosts:        *request.Likes.OnMyPosts,
		LikesOnMyComments:     *request.Likes.OnMyComments,
		NewSubscribersEnabled: *request.NewSubscribers,
		DonationsEnabled:      *request.Donations,
	}
	if err := u.settings.SaveSettings(ctx, recipientID, settings); err != nil {
		return nil, err
	}
	
	return dto.ToSettingsResponse(settings), nil
}
