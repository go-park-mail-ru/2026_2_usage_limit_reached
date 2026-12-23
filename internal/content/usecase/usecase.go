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
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
)

var (
	ErrForbidden                      = errors.New("forbidden")
	ErrUnauthorized                   = errors.New("unauthorized")
	ErrValidation                     = errors.New("validation error")
	ErrNotFound                       = errors.New("not found")
	ErrConflict                       = errors.New("post update conflict")
	ErrCommentParentDeleted           = errors.New("comment parent deleted")
	ErrCommentVersionConflict         = errors.New("comment version conflict")
	ErrCommentAccessChanged           = errors.New("comment post access changed")
	ErrInvalidCursor                  = errors.New("invalid cursor")
	ErrPublicationAudienceUnavailable = errors.New("publication audience unavailable")
)

var repoErrors = []struct{ from, to error }{
	{models.ErrPostNotFound, ErrNotFound},
	{models.ErrInvalidAuthorID, ErrForbidden},
	{models.ErrUnauthorized, ErrUnauthorized},
	{models.ErrPostValidation, ErrValidation},
	{models.ErrPostConflict, ErrConflict},
	{models.ErrMediaNotFound, ErrNotFound},
	{models.ErrCommentNotFound, ErrNotFound},
	{models.ErrCommentConflict, ErrCommentVersionConflict},
	{models.ErrCommentParentMissing, ErrNotFound},
	{models.ErrCommentParentDeleted, ErrCommentParentDeleted},
	{models.ErrCommentAccessChanged, ErrCommentAccessChanged},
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
	WithinPostTx(context.Context, func(PostTx) error) error
	GetPublicationAudience(context.Context, uuid.UUID, *uuid.UUID, int) ([]publication.AudienceRecipient, error)
	CompletePublicationAudience(context.Context, uuid.UUID) error

	CreatePost(ctx context.Context, userID *uuid.UUID, p models.Post) (uuid.UUID, error)
	GetPost(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error)
	GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyNewDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetMyOldDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int, filters dto.FeedFilters) ([]*dto.PostPreview, error)
	GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error)
	GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error)
	GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error)
	UpdatePost(ctx context.Context, userID *uuid.UUID, p models.Post, lastUpdatedAt time.Time) ([]string, error)
	DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) ([]string, error)

	CreateMedia(ctx context.Context, m models.Media) (models.Media, error)
	CountPendingMedia(ctx context.Context, authorID uuid.UUID) (int64, error)
	GetMediaForAccess(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, mediaID uuid.UUID) (models.Media, error)

	ListLikes(context.Context, dto.LikeTarget, models.CommentPostAccess, *dto.LikeCursor, int) ([]dto.LikeRow, error)
	LikePost(ctx context.Context, userID *uuid.UUID, tiers []uuid.UUID, postID uuid.UUID) (int64, error)
	DeletePostLike(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error)

	GetPostAccessRequirements(ctx context.Context, postIDs []uuid.UUID) (map[uuid.UUID]*uuid.UUID, error)
	GetNotificationPostCandidates(ctx context.Context, postIDs []uuid.UUID) ([]*models.NotificationPostCandidate, error)
	GetPostAccess(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*models.PostAccess, error)

	GetNewComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetOldComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetPopularComments(ctx context.Context, params dto.CommentListParams, cursor *dto.PopularCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetNewCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetOldCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetPopularCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error)
	GetCommentContext(ctx context.Context, params dto.CommentContextParams, access models.CommentPostAccess) (*models.CommentContext, error)
	GetCommentPostAccess(ctx context.Context, postID uuid.UUID) (*models.CommentPostAccess, error)
	CreateComment(ctx context.Context, comment models.Comment, access models.CommentPostAccess) (*models.Comment, error)
	GetCommentPostID(ctx context.Context, commentID uuid.UUID) (uuid.UUID, error)
	LikeComment(ctx context.Context, commentID, postID, userID uuid.UUID, access models.CommentPostAccess) (int64, error)
	DeleteCommentLike(ctx context.Context, commentID, userID uuid.UUID) (int64, error)
	GetEditableCommentPostID(ctx context.Context, commentID, userID uuid.UUID) (uuid.UUID, error)
	UpdateComment(ctx context.Context, comment models.Comment, lastUpdatedAt time.Time, access models.CommentPostAccess) (*models.Comment, error)
	DeleteComment(ctx context.Context, commentID, userID uuid.UUID) error

	GetStatisticsPosts(ctx context.Context, query dto.PostStatisticsQuery, after *dto.PostStatisticsCursor, limit int) ([]dto.PostStatisticsItem, error)
	GetStatisticsPostsByIDs(ctx context.Context, query dto.PostStatisticsQuery, ids []uuid.UUID) ([]dto.PostStatisticsItem, error)
	CreatePostView(ctx context.Context, userID, postID uuid.UUID) error
}

type IdentityClient interface {
	GetUsers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*identitycontracts.UserInfo, error)
	GetUserByUsername(ctx context.Context, username string) (*identitycontracts.UserInfo, error)
}

type MonetizationClient interface {
	ResolvePublicationAudience(context.Context, publication.ResolvePublicationAudienceRequest, func([]publication.AudienceRecipient) error) error

	RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error
	GetPostStatistics(ctx context.Context, params monetizationcontracts.PostStatisticsRequest) (*monetizationcontracts.PostStatisticsPage, error)
	CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []monetizationcontracts.AccessQuery, includeRestriction bool) (map[uuid.UUID]monetizationcontracts.AccessDecision, error)
	ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]monetizationcontracts.TierValidation, error)
	ListAccessibleTiers(ctx context.Context, viewerID *uuid.UUID) ([]uuid.UUID, error)
}

func (uc *ContentUsecase) accessibleTiers(ctx context.Context, userID *uuid.UUID) ([]uuid.UUID, error) {
	if uc.monetization == nil {
		return nil, nil
	}

	tiers, err := uc.monetization.ListAccessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list accessible tiers: %w", err)
	}

	return tiers, nil
}

type ContentValidator interface {
	IsValidSanitizedPostBody(raw, sanitized string) bool
	IsValidCommentText(text string) bool
}

type MediaLimits = validator.MediaLimits

type ContentUsecase struct {
	repo         Repository
	identity     IdentityClient
	monetization MonetizationClient
	sanitizer    *sanitizer.Sanitizer
	validator    ContentValidator
	attLimits    MediaLimits
	media        MediaStorage
	logger       *slog.Logger
}

func New(r Repository, ic IdentityClient, mc MonetizationClient, s *sanitizer.Sanitizer, v ContentValidator, limits MediaLimits, media MediaStorage, logger *slog.Logger) *ContentUsecase {
	return &ContentUsecase{
		repo:         r,
		identity:     ic,
		monetization: mc,
		sanitizer:    s,
		validator:    v,
		attLimits:    limits,
		media:        media,
		logger:       logger,
	}
}
