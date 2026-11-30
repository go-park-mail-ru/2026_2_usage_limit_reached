package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
)

var (
	ErrForbidden    = errors.New("forbidden")
	ErrUnauthorized = errors.New("unauthorized")
	ErrValidation   = errors.New("validation error")
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("post update conflict")
)

var repoErrors = []struct{ from, to error }{
	{models.ErrPostNotFound, ErrNotFound},
	{models.ErrInvalidAuthorID, ErrForbidden},
	{models.ErrUnauthorized, ErrUnauthorized},
	{models.ErrPostValidation, ErrValidation},
	{models.ErrPostConflict, ErrConflict},
	{models.ErrMediaNotFound, ErrNotFound},
}

func mapRepoError(op string, err error) error {
	for _, e := range repoErrors {
		if errors.Is(err, e.from) {
			return fmt.Errorf("%s: %w", op, e.to)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

type Repository interface {
	CreatePost(ctx context.Context, userID *uuid.UUID, p models.Post) (uuid.UUID, error)
	GetPost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error)
	GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyNewDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyOldDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error)
	UpdatePost(ctx context.Context, userID *uuid.UUID, p models.Post, lastUpdatedAt time.Time) ([]string, error)
	DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) ([]string, error)

	CreateMedia(ctx context.Context, m models.Media) (models.Media, error)
	CountPendingMedia(ctx context.Context, authorID uuid.UUID) (int64, error)
	GetMediaForAccess(ctx context.Context, userID *uuid.UUID, mediaID uuid.UUID) (models.Media, error)

	LikePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error)
	DeletePostLike(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error)

	GetPostAccessRequirements(ctx context.Context, postIDs []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error)
	GetPostAccess(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*models.PostAccess, error)
}

type IdentityClient interface {
	GetUsers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*identitycontracts.UserInfo, error)
	GetUserByUsername(ctx context.Context, username string) (*identitycontracts.UserInfo, error)
}

type MonetizationClient interface {
	CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []monetizationcontracts.AccessQuery, includeRestriction bool) (map[uuid.UUID]monetizationcontracts.AccessDecision, error)
	ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]monetizationcontracts.TierValidation, error)
}

// Проверка тела поста после санитайзинга. Интерфейс определен здесь, чтобы usecase не зависел от пакета validator целиком
type SanitizedBodyValidator interface {
	IsValidSanitizedPostBody(raw, sanitized string) bool
}

// Лимиты вложений. Интерфейс определён здесь, чтобы usecase не зависел от пакета validator целиком
type AttachmentLimiter interface {
	MaxImageSize() int64
	MaxVideoSize() int64
	MaxAudioSize() int64
	MaxFileSize() int64
	MaxPostAttachments() int
	MaxPendingMedia() int
}

type ContentUsecase struct {
	repo           Repository
	identity       IdentityClient
	monetization   MonetizationClient
	sanitizer      *sanitizer.Sanitizer
	bodyCheck      SanitizedBodyValidator
	attLimits      AttachmentLimiter
	media          MediaStorage
	avatarBasePath string
	logger         *slog.Logger
}

func New(
	r Repository,
	ic IdentityClient,
	mc MonetizationClient,
	s *sanitizer.Sanitizer,
	v SanitizedBodyValidator,
	abp string,
	limits AttachmentLimiter,
	media MediaStorage,
	logger *slog.Logger,
) *ContentUsecase {
	return &ContentUsecase{
		repo:           r,
		identity:       ic,
		monetization:   mc,
		sanitizer:      s,
		bodyCheck:      v,
		attLimits:      limits,
		media:          media,
		avatarBasePath: abp,
		logger:         logger,
	}
}
