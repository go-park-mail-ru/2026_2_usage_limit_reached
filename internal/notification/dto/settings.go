package dto

import (
	"errors"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
)

var ErrInvalidSettingsRequest = errors.New("invalid notification settings request")

//easyjson:json
type NewPostsSettings struct {
	Enabled bool   `json:"enabled" validate:"required"`
	Scope   string `json:"scope" validate:"required"`
}

//easyjson:json
type CommentsSettings struct {
	Enabled     bool `json:"enabled" validate:"required"`
	OnMyPosts   bool `json:"on_my_posts" validate:"required"`
	RepliesToMe bool `json:"replies_to_me" validate:"required"`
}

//easyjson:json
type LikesSettings struct {
	OnMyPosts    bool `json:"on_my_posts" validate:"required"`
	OnMyComments bool `json:"on_my_comments" validate:"required"`
}

//easyjson:json
type SettingsResponse struct {
	NewPosts       NewPostsSettings `json:"new_posts" validate:"required"`
	Comments       CommentsSettings `json:"comments" validate:"required"`
	Likes          LikesSettings    `json:"likes" validate:"required"`
	NewSubscribers bool             `json:"new_subscribers" validate:"required"`
	Donations      bool             `json:"donations" validate:"required"`
}

//easyjson:json
type NewPostsSettingsRequest struct {
	Enabled *bool   `json:"enabled" validate:"required"`
	Scope   *string `json:"scope" validate:"required"`
}

//easyjson:json
type CommentsSettingsRequest struct {
	Enabled     *bool `json:"enabled" validate:"required"`
	OnMyPosts   *bool `json:"on_my_posts" validate:"required"`
	RepliesToMe *bool `json:"replies_to_me" validate:"required"`
}

//easyjson:json
type LikesSettingsRequest struct {
	OnMyPosts    *bool `json:"on_my_posts" validate:"required"`
	OnMyComments *bool `json:"on_my_comments" validate:"required"`
}

//easyjson:json
type SettingsRequest struct {
	NewPosts       *NewPostsSettingsRequest `json:"new_posts" validate:"required"`
	Comments       *CommentsSettingsRequest `json:"comments" validate:"required"`
	Likes          *LikesSettingsRequest    `json:"likes" validate:"required"`
	NewSubscribers *bool                    `json:"new_subscribers" validate:"required"`
	Donations      *bool                    `json:"donations" validate:"required"`
}

func (r SettingsRequest) Validate() error {
	if r.NewPosts == nil || r.NewPosts.Enabled == nil || r.NewPosts.Scope == nil {
		return ErrInvalidSettingsRequest
	}
	if r.Comments == nil || r.Comments.Enabled == nil ||
		r.Comments.OnMyPosts == nil || r.Comments.RepliesToMe == nil {
		return ErrInvalidSettingsRequest
	}
	if r.Likes == nil || r.Likes.OnMyPosts == nil || r.Likes.OnMyComments == nil {
		return ErrInvalidSettingsRequest
	}
	if r.NewSubscribers == nil || r.Donations == nil {
		return ErrInvalidSettingsRequest
	}
	scope := models.NewPostsScope(*r.NewPosts.Scope)
	if scope != models.NewPostsScopeAccessible && scope != models.NewPostsScopeAll {
		return ErrInvalidSettingsRequest
	}
	return nil
}

func ToSettingsResponse(s *models.Settings) *SettingsResponse {
	if s == nil {
		return nil
	}

	return &SettingsResponse{
		NewPosts: NewPostsSettings{
			Enabled: s.NewPostsEnabled,
			Scope:   string(s.NewPostsScope),
		},
		Comments: CommentsSettings{
			Enabled:     s.CommentsEnabled,
			OnMyPosts:   s.CommentsOnMyPosts,
			RepliesToMe: s.CommentsRepliesToMe,
		},
		Likes: LikesSettings{
			OnMyPosts:    s.LikesOnMyPosts,
			OnMyComments: s.LikesOnMyComments,
		},
		NewSubscribers: s.NewSubscribersEnabled,
		Donations:      s.DonationsEnabled,
	}
}
