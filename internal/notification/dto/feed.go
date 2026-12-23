package dto

import (
	"time"

	"github.com/google/uuid"
)

//easyjson:json
type FeedCursor struct {
	RecipientID uuid.UUID `json:"recipient_id"`
	Status      string    `json:"status"`
	Category    string    `json:"category"`
	CreatedAt   time.Time `json:"created_at"`
	ID          uuid.UUID `json:"id"`
}

type FeedRequest struct {
	RecipientID uuid.UUID
	Status      string
	Category    string
	Cursor      *FeedCursor
}

type FeedItem struct {
	ID          uuid.UUID
	Type        string
	CreatedAt   time.Time
	ReadAt      *time.Time
	ActorID     *uuid.UUID
	PostID      *uuid.UUID
	CommentID   *uuid.UUID
	TierName    *string
	AmountMinor *int64
	Currency    *string
	IsAnonymous bool
	LikesCount  int
}

type FeedPage struct {
	Items       []*NotificationResponse
	Next        *FeedCursor
	UnreadCount int64
}

//easyjson:json
type ActorResponse struct {
	ID        uuid.UUID `json:"id" validate:"required"`
	Username  string    `json:"username" validate:"required"`
	Nickname  string    `json:"nickname" validate:"required"`
	AvatarURL *string   `json:"avatar_url" extensions:"x-nullable" validate:"required"`
}

//easyjson:json
type NotificationResponse struct {
	ID        uuid.UUID      `json:"id" validate:"required"`
	Type      string         `json:"type" validate:"required"`
	CreatedAt time.Time      `json:"created_at" validate:"required"`
	ReadAt    *time.Time     `json:"read_at" extensions:"x-nullable" validate:"required"`
	Actor     *ActorResponse `json:"actor" extensions:"x-nullable" validate:"required"`
	// Data shape depends on Type.
	Data any `json:"data" validate:"required" oneOf:"dto.PostPublishedData,dto.PostLikedData,dto.CommentData,dto.CommentLikedData,dto.SubscriberJoinedData,dto.DonationReceivedData"`
}

//easyjson:json
type CommentData struct {
	PostID    uuid.UUID `json:"post_id" validate:"required"`
	PostTitle *string   `json:"post_title" extensions:"x-nullable" validate:"required"`
	CommentID uuid.UUID `json:"comment_id" validate:"required"`
}

//easyjson:json
type PostPublishedData struct {
	PostID           uuid.UUID `json:"post_id" validate:"required"`
	PostTitle        *string   `json:"post_title" extensions:"x-nullable" validate:"required"`
	Locked           bool      `json:"locked" validate:"required"`
	RequiredTierName *string   `json:"required_tier_name" extensions:"x-nullable" validate:"required"`
}

//easyjson:json
type PostLikedData struct {
	PostID     uuid.UUID `json:"post_id" validate:"required"`
	PostTitle  *string   `json:"post_title" extensions:"x-nullable" validate:"required"`
	LikesCount int       `json:"likes_count" validate:"required"`
}

//easyjson:json
type CommentLikedData struct {
	PostID     uuid.UUID `json:"post_id" validate:"required"`
	PostTitle  *string   `json:"post_title" extensions:"x-nullable" validate:"required"`
	CommentID  uuid.UUID `json:"comment_id" validate:"required"`
	LikesCount int       `json:"likes_count" validate:"required"`
}

//easyjson:json
type SubscriberJoinedData struct {
	TierName string `json:"tier_name" validate:"required"`
}

//easyjson:json
type DonationReceivedData struct {
	AmountMinor int64  `json:"amount_minor" validate:"required"`
	Currency    string `json:"currency" validate:"required"`
	IsAnonymous bool   `json:"is_anonymous" validate:"required"`
}

//easyjson:json
type FeedResponse struct {
	Items       []*NotificationResponse `json:"items" validate:"required"`
	NextCursor  *string                 `json:"next_cursor" extensions:"x-nullable" validate:"required"`
	UnreadCount int64                   `json:"unread_count" validate:"required"`
}

//easyjson:json
type UnreadCountResponse struct {
	UnreadCount int64 `json:"unread_count"`
}

//easyjson:json
type ReadNotificationResponse struct {
	ReadAt      time.Time `json:"read_at"`
	UnreadCount int64     `json:"unread_count"`
}

//easyjson:json
type ReadAllNotificationsResponse struct {
	MarkedCount int64 `json:"marked_count"`
	UnreadCount int64 `json:"unread_count"`
}
