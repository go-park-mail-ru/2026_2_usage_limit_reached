package dto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

type OptionalUUID struct {
	Set   bool
	Value *uuid.UUID
}

func (o *OptionalUUID) UnmarshalJSON(data []byte) error {
	o.Set = true
	o.Value = nil

	if string(data) == "null" {
		return nil
	}

	var id uuid.UUID
	if err := json.Unmarshal(data, &id); err != nil {
		return fmt.Errorf("parse uuid: %w", err)
	}

	if id == uuid.Nil {
		return fmt.Errorf("uuid must not be empty")
	}

	o.Value = &id

	return nil
}

type PostRequest struct {
	Title             string                         `json:"title" example:"Мой первый пост"`
	Body              string                         `json:"body" example:"Текст поста"`
	Status            string                         `json:"status" enums:"draft,published" example:"published"`
	LastUpdatedAt     *time.Time                     `json:"last_updated_at,omitempty" example:"2026-11-02T12:00:00Z"`
	MinTierID         Optional[uuid.UUID]            `json:"min_tier_id" swaggertype:"string"`
	AccessSchedule    Optional[[]AccessStageRequest] `json:"access_schedule"`
	PublicationEndsAt Optional[time.Time]            `json:"publication_ends_at" swaggertype:"string"`
	CoverID           OptionalUUID                   `json:"cover_id" swaggertype:"string" example:"0b1608ac-559b-46a4-9fa4-86dec936b509"`
}

func (r PostRequest) Validate(v *validator.Validator) error {
	errs := make([]error, 0)
	switch {
	case !v.IsValidPostTitle(r.Title):
		errs = append(errs, fmt.Errorf("invalid title"))
	case !v.IsValidPostBody(r.Body):
		errs = append(errs, fmt.Errorf("invalid body"))
	case !v.IsValidPostStatus(r.Status):
		errs = append(errs, fmt.Errorf("invalid status"))
	}
	if len(errs) != 0 {
		errs = append(errs, validator.ErrValidation)
		return errors.Join(errs...)
	}
	return nil
}

type CreatePostResponse struct {
	ID uuid.UUID `json:"id" example:"00000000-0000-4000-8000-000000000101"`
}

type AuthorResponse struct {
	ID        uuid.UUID `json:"id" example:"00000000-0000-4000-8000-000000000001"`
	Username  string    `json:"username" example:"username123"`
	Nickname  string    `json:"nickname" example:"nickname_123"`
	AvatarUrl *string   `json:"avatar_url" example:"avatars/user-1.png"`
}

type AccessTierReference struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type AccessRestriction struct {
	Reason                    string               `json:"reason"`
	RequiredTier              AccessTierReference  `json:"required_tier"`
	CurrentTier               *AccessTierReference `json:"current_tier,omitempty"`
	LowestAvailablePriceMinor int64                `json:"lowest_available_price_minor"`
	Currency                  string               `json:"currency"`
}

type AccessStageResponse struct {
	StartsAt  time.Time  `json:"starts_at" example:"2026-11-23T15:00:00Z"`
	MinTierID *uuid.UUID `json:"min_tier_id"`
}

type PostAuthorAccess struct {
	MinTierID         *uuid.UUID            `json:"min_tier_id"`
	AccessSchedule    []AccessStageResponse `json:"access_schedule"`
	PublicationEndsAt *time.Time            `json:"publication_ends_at" example:"2027-01-20T15:00:00Z"`
}

type PostInfo struct {
	ID                uuid.UUID          `json:"id" example:"00000000-0000-4000-8000-000000000101"`
	Author            AuthorResponse     `json:"author"`
	Title             string             `json:"title" example:"Мой первый пост"`
	Body              string             `json:"body" example:"Текст поста"`
	Status            string             `json:"status" example:"published"`
	RequiredTierID    *uuid.UUID         `json:"-"`
	AccessRestriction *AccessRestriction `json:"access_restriction"`
	PublishedAt       *time.Time         `json:"published_at" example:"2026-09-01T12:00:00Z"`
	CreatedAt         time.Time          `json:"created_at" example:"2026-09-01T11:00:00Z"`
	UpdatedAt         time.Time          `json:"updated_at" example:"2026-09-01T12:00:00Z"`
	Locked            bool               `json:"locked" example:"false"`
	LikesCount        int64              `json:"likes_count" example:"12"`
	LikedByUser       bool               `json:"liked_by_user" example:"true"`
	Attachments       []*Attachment      `json:"attachments"`
	CoverURL          *string            `json:"cover_url" example:"/api/attachments/00000000-0000-4000-8000-000000000301"`
	CoverMediaID      *uuid.UUID         `json:"-"`

	*PostAuthorAccess
}

type PostPreview struct {
	ID                   uuid.UUID      `json:"id" example:"00000000-0000-4000-8000-000000000101"`
	Author               AuthorResponse `json:"author"`
	Title                string         `json:"title" example:"Мой первый пост"`
	BodyPreview          string         `json:"body_preview" example:"Первые 200 символов текста поста"`
	RequiredTierID       *uuid.UUID     `json:"-"`
	PublishedOrUpdatedAt *time.Time     `json:"published_or_updated_at" example:"2026-09-01T12:00:00Z"`
	Locked               bool           `json:"locked" example:"false"`
	LikesCount           int64          `json:"likes_count" example:"12"`
	LikedByUser          bool           `json:"liked_by_user" example:"true"`
	CoverURL             *string        `json:"cover_url" example:"/api/attachments/00000000-0000-4000-8000-000000000301"`
	CoverMediaID         *uuid.UUID     `json:"-"`
}

type PostsPageResponse struct {
	Items      []*PostPreview `json:"items"`
	NextCursor *string        `json:"next_cursor" example:"eyJraW5kIjoibmV3X3Bvc3RzIn0"`
}

type TimedPostsCursor struct {
	PublishedOrUpdatedAt time.Time `json:"published_or_updated_at"`
	PostID               uuid.UUID `json:"post_id"`
}

type PopularPostsCursor struct {
	Likes       int64     `json:"likes"`
	PublishedAt time.Time `json:"published_at"`
	PostID      uuid.UUID `json:"post_id"`
}

type (
	TimedPostsPage   feed.Page[*PostPreview, TimedPostsCursor]
	PopularPostsPage feed.Page[*PostPreview, PopularPostsCursor]
)

type PostLikeResponse struct {
	LikesCount  int64 `json:"likes_count" example:"13"`
	LikedByUser bool  `json:"liked_by_user" example:"true"`
}

type Optional[T any] struct {
	Set   bool
	Value *T // nil при явном null
}

func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(bytes.TrimSpace(b)) == "null" {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

type AccessStageRequest struct {
	StartsAt  *time.Time `json:"starts_at"`
	MinTierID *uuid.UUID `json:"min_tier_id"`
}

type AttachmentType = models.MediaType

const (
	AttachmentTypeImage = models.MediaTypeImage
	AttachmentTypeVideo = models.MediaTypeVideo
	AttachmentTypeAudio = models.MediaTypeAudio
	AttachmentTypeFile  = models.MediaTypeFile
)

type Attachment struct {
	ID        uuid.UUID      `json:"id" example:"00000000-0000-4000-8000-000000000301"`
	MediaType AttachmentType `json:"media_type" enums:"image,video,audio,file" example:"image"`
	MimeType  string         `json:"mime_type" example:"image/jpeg"`
	Name      string         `json:"name" example:"Студия.jpg"`
	SizeBytes int64          `json:"size_bytes" example:"430080"`
	URL       string         `json:"url" example:"/api/attachments/00000000-0000-4000-8000-000000000301"`
}

type AttachmentUpload struct {
	File     io.ReadSeeker
	Size     int64
	Filename string
}

type AttachmentRange struct {
	Start         int64
	End           int64
	Unsatisfiable bool
}

type AttachmentStream struct {
	Attachment *Attachment
	Body       io.ReadCloser
	Offset     int64
	Length     int64
}

type AttachmentFilter string

const (
	AttachmentFilterAny   AttachmentFilter = "any"
	AttachmentFilterVideo AttachmentFilter = "video"
	AttachmentFilterImage AttachmentFilter = "image"
	AttachmentFilterAudio AttachmentFilter = "audio"
	AttachmentFilterFile  AttachmentFilter = "file"
)

func (t AttachmentFilter) IsValid() bool {
	switch t {
	case AttachmentFilterAny, AttachmentFilterVideo, AttachmentFilterImage, AttachmentFilterAudio, AttachmentFilterFile:
		return true
	default:
		return false
	}
}

type FeedFilters struct {
	Query          string
	Tag            string
	AttachmentType AttachmentFilter
	AccessibleOnly bool
}

func (f FeedFilters) Validate(v *validator.Validator) error {
	if !v.IsValidSearchQuery(f.Query) {
		return fmt.Errorf("invalid search query: %w", validator.ErrValidation)
	}

	return nil
}
