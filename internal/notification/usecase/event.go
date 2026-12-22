package usecase

import (
	"context"
	"fmt"
	"strings"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	monetizationcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
)

type EventTx interface {
	SavePublicationPage(context.Context, models.NotificationEvent, string, string, []publication.AudienceRecipient) ([]uuid.UUID, bool, error)
	LockFeed(context.Context, uuid.UUID) error
	ApplyLike(context.Context, models.NotificationEvent, models.LikeContribution, bool) (bool, error)
	RemoveLike(context.Context, models.LikeContribution) (bool, error)
	InsertEventIfNew(ctx context.Context, event models.NotificationEvent) (bool, error)
	GetSettings(ctx context.Context, recipientID uuid.UUID) (*models.Settings, error)
	InsertNotification(ctx context.Context, event models.NotificationEvent) error
}

type Transactor interface {
	WithinTx(ctx context.Context, fn func(EventTx) error) error
}

type FeedNotifier interface {
	Notify(uuid.UUID)
}

type Usecase struct {
	notifier        FeedNotifier
	tx              Transactor
	settings        SettingsRepository
	feed            FeedRepository
	identity        IdentityClient
	content         ContentClient
	publicationRepo PublicationRepository
}

func New(tx Transactor, settings SettingsRepository, feed FeedRepository, identity IdentityClient, content ContentClient, publicationRepo PublicationRepository, notifier FeedNotifier) *Usecase {
	return &Usecase{
		tx: tx, settings: settings, feed: feed, identity: identity, content: content,
		publicationRepo: publicationRepo, notifier: notifier,
	}
}

func (u *Usecase) ProcessEvent(ctx context.Context, input *dto.EventInput) error {
	if input == nil || input.ID == uuid.Nil || input.OccurredAt.IsZero() {
		return fmt.Errorf("%w: invalid event_id or occurred_at", models.ErrInvalidEvent)
	}

	event := models.NotificationEvent{
		ID:         input.ID,
		OccurredAt: input.OccurredAt,
	}

	var (
		isEnabled func(*models.Settings) bool
		like      *models.LikeContribution
	)

	switch payload := input.Payload.(type) {
	case *contentcontract.PostPublished:
		if payload == nil || input.Source != "content" || payload.PostID == uuid.Nil || payload.AuthorID == uuid.Nil {
			return fmt.Errorf("%w: invalid post_published payload or source", models.ErrInvalidEvent)
		}
		event.Type, event.PostID, event.ActorID = payload.EventType(), &payload.PostID, &payload.AuthorID

		return u.processPublication(ctx, event)
	case *contentcontract.CommentCreated:
		if payload == nil || input.Source != "content" || payload.PostID == uuid.Nil || payload.CommentID == uuid.Nil {
			return fmt.Errorf("%w: invalid comment_created payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = &payload.CommentAuthorID, payload.PostAuthorID
		event.PostID, event.CommentID = &payload.PostID, &payload.CommentID

		isEnabled = func(s *models.Settings) bool { return s.CommentsEnabled && s.CommentsOnMyPosts }
	case *contentcontract.CommentReplied:
		if payload == nil || input.Source != "content" || payload.PostID == uuid.Nil || payload.CommentID == uuid.Nil {
			return fmt.Errorf("%w: invalid comment_replied payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = &payload.CommentAuthorID, payload.ParentAuthorID
		event.PostID, event.CommentID = &payload.PostID, &payload.CommentID

		isEnabled = func(s *models.Settings) bool { return s.CommentsEnabled && s.CommentsRepliesToMe }
	case *contentcontract.PostLiked:
		if payload == nil || input.Source != "content" || payload.PostID == uuid.Nil {
			return fmt.Errorf("%w: invalid post_liked payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = &payload.LikerID, payload.PostAuthorID
		event.PostID = &payload.PostID

		if payload.LikeID != uuid.Nil {
			like = &models.LikeContribution{LikeID: payload.LikeID, PostID: payload.PostID, ActorID: payload.LikerID, RecipientID: payload.PostAuthorID}
		}

		isEnabled = func(s *models.Settings) bool { return s.LikesOnMyPosts }
	case *contentcontract.CommentLiked:
		if payload == nil || input.Source != "content" || payload.LikeID == uuid.Nil || payload.PostID == uuid.Nil || payload.CommentID == uuid.Nil {
			return fmt.Errorf("%w: invalid comment_liked payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = &payload.LikerID, payload.CommentAuthorID
		event.PostID, event.CommentID = &payload.PostID, &payload.CommentID
		like = &models.LikeContribution{LikeID: payload.LikeID, PostID: payload.PostID, CommentID: &payload.CommentID, ActorID: payload.LikerID, RecipientID: payload.CommentAuthorID}

		isEnabled = func(s *models.Settings) bool { return s.LikesOnMyComments }
	case *contentcontract.PostUnliked:
		if payload == nil {
			return models.ErrInvalidEvent
		}

		return u.removeLike(ctx, input.Source, models.LikeContribution{
			LikeID: payload.LikeID, PostID: payload.PostID, ActorID: payload.LikerID, RecipientID: payload.PostAuthorID,
		})
	case *contentcontract.CommentUnliked:
		if payload == nil || payload.CommentID == uuid.Nil {
			return models.ErrInvalidEvent
		}

		return u.removeLike(ctx, input.Source, models.LikeContribution{
			LikeID: payload.LikeID, PostID: payload.PostID, CommentID: &payload.CommentID,
			ActorID: payload.LikerID, RecipientID: payload.CommentAuthorID,
		})
	case *monetizationcontract.SubscriberJoined:
		if payload == nil || input.Source != "monetization" || strings.TrimSpace(payload.TierName) == "" {
			return fmt.Errorf("%w: invalid subscriber_joined payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = &payload.ReaderID, payload.AuthorID
		event.TierName = &payload.TierName

		isEnabled = func(s *models.Settings) bool { return s.NewSubscribersEnabled }
	case *monetizationcontract.DonationReceived:
		if payload == nil || input.Source != "monetization" || payload.AmountMinor <= 0 ||
			!validCurrency(payload.Currency) || (payload.DonorID == nil) != payload.IsAnonymous {
			return fmt.Errorf("%w: invalid donation_received payload or source", models.ErrInvalidEvent)
		}

		event.ActorID, event.RecipientID = payload.DonorID, payload.AuthorID
		event.IsAnonymous = payload.IsAnonymous
		event.AmountMinor, event.Currency = &payload.AmountMinor, &payload.Currency

		isEnabled = func(s *models.Settings) bool { return s.DonationsEnabled }
	default:
		return fmt.Errorf("%w: unsupported payload %T", models.ErrInvalidEvent, input.Payload)
	}

	if event.RecipientID == uuid.Nil || (event.ActorID != nil && *event.ActorID == uuid.Nil) {
		return fmt.Errorf("%w: missing actor or recipient ID", models.ErrInvalidEvent)
	}

	event.Type = input.Payload.EventType()

	var changed bool
	err := u.tx.WithinTx(ctx, func(tx EventTx) error {
		if err := tx.LockFeed(ctx, event.RecipientID); err != nil {
			return err
		}

		inserted, err := tx.InsertEventIfNew(ctx, event)
		if err != nil || !inserted {
			return err
		}

		if event.ActorID != nil && *event.ActorID == event.RecipientID {
			return nil
		}

		settings, err := tx.GetSettings(ctx, event.RecipientID)
		if err != nil {
			return err
		}

		if like != nil {
			var err error
			changed, err = tx.ApplyLike(ctx, event, *like, isEnabled(settings))
			return err
		}

		if !isEnabled(settings) {
			return nil
		}

		if err := tx.InsertNotification(ctx, event); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err == nil && changed && u.notifier != nil {
		u.notifier.Notify(event.RecipientID)
	}
	return err
}

func (u *Usecase) removeLike(ctx context.Context, source string, like models.LikeContribution) error {
	if source != "content" || like.LikeID == uuid.Nil || like.PostID == uuid.Nil ||
		like.ActorID == uuid.Nil || like.RecipientID == uuid.Nil || like.ActorID == like.RecipientID {
		return fmt.Errorf("%w: invalid unlike payload or source", models.ErrInvalidEvent)
	}

	var changed bool
	err := u.tx.WithinTx(ctx, func(tx EventTx) error {
		if err := tx.LockFeed(ctx, like.RecipientID); err != nil {
			return err
		}
		var err error
		changed, err = tx.RemoveLike(ctx, like)
		return err
	})
	if err == nil && changed && u.notifier != nil {
		u.notifier.Notify(like.RecipientID)
	}
	return err
}

func validCurrency(currency string) bool {
	if len(currency) != 3 {
		return false
	}

	for _, c := range currency {
		if c < 'A' || c > 'Z' {
			return false
		}
	}

	return true
}
