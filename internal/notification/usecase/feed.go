package usecase

import (
	"context"
	"errors"
	"fmt"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	identitycontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

const notificationPageSize = 20

var (
	ErrInvalidFilter        = errors.New("invalid notification filter")
	ErrInvalidCursor        = errors.New("invalid notification cursor")
	ErrNotificationNotFound = errors.New("notification not found")
)

type FeedRepository interface {
	ListNotifications(context.Context, dto.FeedRequest, []string, int) ([]*dto.FeedItem, int64, error)
	CountUnread(context.Context, uuid.UUID, []string) (int64, error)
	MarkRead(context.Context, uuid.UUID, uuid.UUID, []string) (*models.MarkReadResult, error)
	MarkAllRead(context.Context, uuid.UUID, []string) (*models.MarkAllReadResult, error)
}

type IdentityClient interface {
	GetUsers(context.Context, []uuid.UUID) (map[uuid.UUID]*identitycontract.UserInfo, error)
}

type ContentClient interface {
	GetPublicationAudience(context.Context, uuid.UUID, string) ([]publication.AudienceRecipient, string, error)
	GetNotificationPosts(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]*contentcontract.NotificationPost, error)
}

func (u *Usecase) MarkRead(ctx context.Context, recipientID, notificationID uuid.UUID, category string) (*dto.ReadNotificationResponse, error) {
	types, valid := notificationTypes(category)
	if !valid {
		return nil, ErrInvalidFilter
	}
	if notificationID == uuid.Nil {
		return nil, ErrNotificationNotFound
	}

	result, err := u.feed.MarkRead(ctx, recipientID, notificationID, types)
	if err != nil {
		if errors.Is(err, models.ErrNotificationNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrNotificationNotFound, err)
		}

		return nil, fmt.Errorf("mark notification read: %w", err)
	}

	if result.Changed && u.notifier != nil {
		u.notifier.Notify(recipientID)
	}

	return &dto.ReadNotificationResponse{
		ReadAt:      result.ReadAt,
		UnreadCount: result.UnreadCount,
	}, nil
}

func (u *Usecase) MarkAllRead(ctx context.Context, recipientID uuid.UUID, category string) (*dto.ReadAllNotificationsResponse, error) {
	types, valid := notificationTypes(category)
	if !valid {
		return nil, ErrInvalidFilter
	}

	result, err := u.feed.MarkAllRead(ctx, recipientID, types)
	if err != nil {
		return nil, fmt.Errorf("mark notifications read: %w", err)
	}

	if result.MarkedCount > 0 && u.notifier != nil {
		u.notifier.Notify(recipientID)
	}

	return &dto.ReadAllNotificationsResponse{
		MarkedCount: result.MarkedCount,
		UnreadCount: result.UnreadCount,
	}, nil
}

func notificationTypes(category string) ([]string, bool) {
	switch category {
	case "":
		return nil, true
	case "posts":
		return []string{"post_published"}, true
	case "comments":
		return []string{"comment_created", "comment_replied"}, true
	case "likes":
		return []string{"post_liked", "comment_liked"}, true
	case "subscriptions":
		return []string{"subscriber_joined"}, true
	case "donations":
		return []string{"donation_received"}, true
	default:
		return nil, false
	}
}

func (u *Usecase) ListNotifications(ctx context.Context, req dto.FeedRequest) (*dto.FeedPage, error) {
	types, valid := notificationTypes(req.Category)
	if !valid || (req.Status != "all" && req.Status != "unread") || req.RecipientID == uuid.Nil {
		return nil, ErrInvalidFilter
	}

	if req.Cursor != nil &&
		(req.Cursor.RecipientID != req.RecipientID ||
			req.Cursor.Status != req.Status ||
			req.Cursor.Category != req.Category ||
			req.Cursor.ID == uuid.Nil ||
			req.Cursor.CreatedAt.IsZero()) {
		return nil, ErrInvalidCursor
	}

	items, count, err := u.feed.ListNotifications(ctx, req, types, notificationPageSize+1)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}

	if items == nil {
		items = []*dto.FeedItem{}
	}

	page := feed.Paginate(items, notificationPageSize, func(item *dto.FeedItem) dto.FeedCursor {
		return dto.FeedCursor{
			RecipientID: req.RecipientID,
			Status:      req.Status,
			Category:    req.Category,
			CreatedAt:   item.CreatedAt,
			ID:          item.ID,
		}
	})

	result, err := u.enrichNotifications(ctx, req.RecipientID, page.Items)
	if err != nil {
		return nil, err
	}

	return &dto.FeedPage{
		Items:       result,
		Next:        page.Next,
		UnreadCount: count,
	}, nil
}

func (u *Usecase) enrichNotifications(ctx context.Context, recipient uuid.UUID, items []*dto.FeedItem) ([]*dto.NotificationResponse, error) {
	result := make([]*dto.NotificationResponse, 0, len(items))
	if len(items) == 0 {
		return result, nil
	}

	actorIDs := make([]uuid.UUID, 0, len(items))
	postIDs := make([]uuid.UUID, 0, len(items))
	seenActors := make(map[uuid.UUID]struct{})
	seenPosts := make(map[uuid.UUID]struct{})

	for _, item := range items {
		if item.ActorID != nil {
			if _, ok := seenActors[*item.ActorID]; !ok {
				seenActors[*item.ActorID] = struct{}{}
				actorIDs = append(actorIDs, *item.ActorID)
			}
		}

		if item.PostID != nil {
			if _, ok := seenPosts[*item.PostID]; !ok {
				seenPosts[*item.PostID] = struct{}{}
				postIDs = append(postIDs, *item.PostID)
			}
		}
	}

	users, err := u.identity.GetUsers(ctx, actorIDs)
	if err != nil {
		return nil, fmt.Errorf("get notification actors: %w", err)
	}

	posts, err := u.content.GetNotificationPosts(ctx, recipient, postIDs)
	if err != nil {
		return nil, fmt.Errorf("get notification posts: %w", err)
	}

	for _, item := range items {
		var actor *dto.ActorResponse

		if item.ActorID != nil {
			if user := users[*item.ActorID]; user != nil && user.Status == "active" {
				actor = &dto.ActorResponse{
					ID:       user.ID,
					Username: user.Username,
					Nickname: user.Nickname,
				}

				if user.AvatarURL != "" {
					avatarURL := user.AvatarURL
					actor.AvatarURL = &avatarURL
				}
			}
		}

		var title *string

		if item.PostID != nil {
			if post := posts[*item.PostID]; post != nil {
				postTitle := post.Title
				title = &postTitle
			}
		}

		var data any

		switch item.Type {
		case "post_published":
			if item.PostID == nil {
				return nil, errors.New("notification missing post id")
			}

			var locked bool
			var requiredTierName *string

			if post := posts[*item.PostID]; post != nil {
				locked = post.Locked
				if locked {
					requiredTierName = post.RequiredTierName
				}
			}

			data = dto.PostPublishedData{
				PostID:           *item.PostID,
				PostTitle:        title,
				Locked:           locked,
				RequiredTierName: requiredTierName,
			}
		case "comment_created", "comment_replied":
			if item.PostID == nil || item.CommentID == nil {
				return nil, errors.New("notification missing post or comment id")
			}

			data = dto.CommentData{
				PostID:    *item.PostID,
				PostTitle: title,
				CommentID: *item.CommentID,
			}
		case "post_liked":
			if item.PostID == nil {
				return nil, errors.New("notification missing post id")
			}

			data = dto.PostLikedData{
				PostID:     *item.PostID,
				PostTitle:  title,
				LikesCount: item.LikesCount,
			}
		case "comment_liked":
			if item.PostID == nil || item.CommentID == nil {
				return nil, errors.New("notification missing post or comment id")
			}

			data = dto.CommentLikedData{
				PostID:     *item.PostID,
				PostTitle:  title,
				CommentID:  *item.CommentID,
				LikesCount: item.LikesCount,
			}
		case "subscriber_joined":
			if item.TierName == nil {
				return nil, errors.New("notification missing tier name")
			}

			data = dto.SubscriberJoinedData{TierName: *item.TierName}
		case "donation_received":
			if item.AmountMinor == nil || item.Currency == nil {
				return nil, errors.New("notification missing donation amount or currency")
			}

			data = dto.DonationReceivedData{
				AmountMinor: *item.AmountMinor,
				Currency:    *item.Currency,
				IsAnonymous: item.IsAnonymous,
			}
		default:
			return nil, fmt.Errorf("unsupported notification type %q", item.Type)
		}

		result = append(result, &dto.NotificationResponse{
			ID:        item.ID,
			Type:      item.Type,
			CreatedAt: item.CreatedAt,
			ReadAt:    item.ReadAt,
			Actor:     actor,
			Data:      data,
		})
	}

	return result, nil
}

func (u *Usecase) GetUnreadCount(ctx context.Context, recipientID uuid.UUID) (*dto.UnreadCountResponse, error) {
	count, err := u.feed.CountUnread(ctx, recipientID, nil)
	if err != nil {
		return nil, fmt.Errorf("count unread notifications: %w", err)
	}

	return &dto.UnreadCountResponse{UnreadCount: count}, nil
}
