package usecase

import (
	"context"
	"fmt"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
)

type EventTx interface {
	InsertEventIfNew(ctx context.Context, event models.NotificationEvent) (bool, error)
	GetSettings(ctx context.Context, recipientID uuid.UUID) (*models.Settings, error)
	InsertNotification(ctx context.Context, event models.NotificationEvent) error
}

type Transactor interface {
	WithinTx(ctx context.Context, fn func(EventTx) error) error
}

type Usecase struct {
	tx       Transactor
	settings SettingsRepository
	feed     FeedRepository
	identity IdentityClient
	content  ContentClient
}

func New(tx Transactor, settings SettingsRepository, feed FeedRepository, identity IdentityClient, content ContentClient) *Usecase {
	return &Usecase{tx: tx, settings: settings, feed: feed, identity: identity, content: content}
}

func (u *Usecase) ProcessEvent(ctx context.Context, input *dto.EventInput) error {
	if input == nil || input.Source != "content" || input.ID == uuid.Nil || input.OccurredAt.IsZero() {
		return fmt.Errorf("%w: invalid source, event_id or occurred_at", models.ErrInvalidEvent)
	}

	event := models.NotificationEvent{
		ID:          input.ID,
		Type:        input.Type,
		OccurredAt:  input.OccurredAt,
		ActorID:     input.ActorID,
		PostID:      input.PostID,
		CommentID:   input.CommentID,
		RecipientID: input.RecipientID,
	}

	switch input.Type {
	case contentcontract.CommentCreatedType, contentcontract.CommentRepliedType:
		if input.CommentID == nil || *input.CommentID == uuid.Nil {
			return fmt.Errorf("%w: comment_id is required", models.ErrInvalidEvent)
		}
	case contentcontract.PostLikedType:
		if input.CommentID != nil {
			return fmt.Errorf("%w: comment_id is not valid for post_liked", models.ErrInvalidEvent)
		}
	default:
		return fmt.Errorf("%w: unsupported type %q", models.ErrInvalidEvent, input.Type)
	}

	if event.ActorID == uuid.Nil || event.PostID == uuid.Nil || event.RecipientID == uuid.Nil {
		return fmt.Errorf("%w: missing actor, post or recipient ID", models.ErrInvalidEvent)
	}

	return u.tx.WithinTx(ctx, func(tx EventTx) error {
		inserted, err := tx.InsertEventIfNew(ctx, event)
		if err != nil || !inserted {
			return err
		}

		if event.ActorID == event.RecipientID {
			return nil
		}

		settings, err := tx.GetSettings(ctx, event.RecipientID)
		if err != nil {
			return err
		}

		if !shouldNotify(event.Type, settings) {
			return nil
		}

		return tx.InsertNotification(ctx, event)
	})
}

func shouldNotify(eventType string, settings *models.Settings) bool {
	switch eventType {
	case contentcontract.CommentCreatedType:
		return settings.CommentsEnabled && settings.CommentsOnMyPosts
	case contentcontract.CommentRepliedType:
		return settings.CommentsEnabled && settings.CommentsRepliesToMe
	case contentcontract.PostLikedType:
		return settings.LikesOnMyPosts
	default:
		return false
	}
}
