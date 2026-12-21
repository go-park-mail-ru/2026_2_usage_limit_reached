package usecase

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/google/uuid"
)

type (
	getTimedPostsFunc       func(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error)
	getPopularPostsFunc     func(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error)
	getUserTimedPostsFunc   func(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error)
	getUserPopularPostsFunc func(ctx context.Context, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, tiers []uuid.UUID, limit int) ([]*dto.PostPreview, error)
)

func (uc *ContentUsecase) CreatePost(ctx context.Context, userID *uuid.UUID, p dto.PostRequest) (uuid.UUID, error) {
	if userID == nil {
		return uuid.Nil, fmt.Errorf("%s: %w", "create post", ErrUnauthorized)
	}

	prepared, err := uc.preparePostBody(p.Body)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s: %w", "create post", err)
	}

	access, err := uc.buildAccess(ctx, *userID, p, nil, time.Now())
	if err != nil {
		return uuid.Nil, mapRepoError("create post", err)
	}

	post := models.Post{
		Title:        p.Title,
		Body:         prepared.body,
		SearchText:   prepared.searchText,
		Status:       p.Status,
		Access:       access,
		Attachments:  prepared.attachments,
		CoverMediaID: p.CoverID.Value,
	}
	postID, err := uc.repo.CreatePost(ctx, userID, post)
	if err != nil {
		return uuid.Nil, mapRepoError("create post", err)
	}
	if post.Status == "published" {
		uc.registerAuthorPost(ctx, *userID, postID)
	}
	return postID, nil
}

func (uc *ContentUsecase) registerAuthorPost(ctx context.Context, authorID, postID uuid.UUID) {
	if err := uc.monetization.RegisterAuthorPost(ctx, authorID, postID); err != nil {
		uc.logger.ErrorContext(ctx, "register author post in monetization",
			"author_id", authorID, "post_id", postID, "error", err)
	}
}

func (uc *ContentUsecase) GetPost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error) {
	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get post: %w", err)
	}

	post, err := uc.repo.GetPost(ctx, userID, tiers, postID)
	if err != nil {
		return nil, mapRepoError("get post", err)
	}

	post.AccessRestriction = nil

	if userID != nil && *userID == post.Author.ID {
		access, err := uc.repo.GetPostAccess(ctx, userID, postID)
		if err != nil {
			return nil, mapRepoError("get post access", err)
		}
		post.PostAuthorAccess = newPostAuthorAccess(access)
	} else if post.Locked {
		decision, err := uc.postAccessRestriction(ctx, userID, post.ID, post.Author.ID)
		if err != nil {
			return nil, fmt.Errorf("get post: %w", err)
		}

		if decision != nil && !decision.Allowed {
			post.AccessRestriction = mapAccessRestriction(decision.Restriction)
		}
	}

	authors, err := uc.getAuthorsInfo(ctx, post.Author.ID)
	if err != nil {
		return nil, err
	}

	author, ok := authors[post.Author.ID]
	if !ok {
		return nil, fmt.Errorf("%w: author user %s not found", ErrNotFound, post.Author.ID)
	}

	post.Author = *author

	return post, nil
}

func newPostAuthorAccess(a *models.PostAccess) *dto.PostAuthorAccess {
	schedule := make([]dto.AccessStageResponse, 0, len(a.Schedule))
	for _, s := range a.Schedule {
		schedule = append(schedule, dto.AccessStageResponse{StartsAt: s.StartsAt, MinTierID: s.MinTierID})
	}

	return &dto.PostAuthorAccess{
		MinTierID:         a.MinTierID,
		AccessSchedule:    schedule,
		PublicationEndsAt: a.PublicationEndsAt,
	}
}

func mapAccessRestriction(r *monetizationcontracts.AccessRestriction) *dto.AccessRestriction {
	if r == nil {
		return nil
	}

	result := &dto.AccessRestriction{
		Reason: r.Reason,
		RequiredTier: dto.AccessTierReference{
			ID:     r.RequiredTier.ID,
			Name:   r.RequiredTier.Name,
			Status: r.RequiredTier.Status,
		},
		LowestAvailablePriceMinor: r.LowestAvailablePriceMinor,
		Currency:                  r.Currency,
	}

	if r.CurrentTier != nil {
		result.CurrentTier = &dto.AccessTierReference{
			ID:     r.CurrentTier.ID,
			Name:   r.CurrentTier.Name,
			Status: r.CurrentTier.Status,
		}
	}

	return result
}

func (uc *ContentUsecase) GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	if userID == nil {
		return nil, fmt.Errorf("%s: %w", "get my new posts", ErrUnauthorized)
	}
	page, err := uc.getTimedPosts(ctx, uc.repo.GetMyNewPosts, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get my new posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetMyOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	if userID == nil {
		return nil, fmt.Errorf("%s: %w", "get my old posts", ErrUnauthorized)
	}
	page, err := uc.getTimedPosts(ctx, uc.repo.GetMyOldPosts, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get my old posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetMyPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) (*dto.PopularPostsPage, error) {
	if userID == nil {
		return nil, fmt.Errorf("%s: %w", "get my popular posts", ErrUnauthorized)
	}
	page, err := uc.getPopularPosts(ctx, uc.repo.GetMyPopularPosts, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get my popular posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetMyNewDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	if userID == nil {
		return nil, fmt.Errorf("%s: %w", "get my new drafts", ErrUnauthorized)
	}
	page, err := uc.getTimedPosts(ctx, uc.repo.GetMyNewDrafts, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get my new drafts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetMyOldDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	if userID == nil {
		return nil, fmt.Errorf("%s: %w", "get my old drafts", ErrUnauthorized)
	}
	page, err := uc.getTimedPosts(ctx, uc.repo.GetMyOldDrafts, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get my old drafts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) (*dto.TimedPostsPage, error) {
	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get new posts: %w", err)
	}
	filters.AccessibleTiers = tiers

	page, err := uc.getTimedPosts(ctx, func(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
		return uc.repo.GetNewPosts(ctx, userID, cursor, limit, filters)
	}, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get new posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) (*dto.TimedPostsPage, error) {
	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get old posts: %w", err)
	}
	filters.AccessibleTiers = tiers

	page, err := uc.getTimedPosts(ctx, func(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
		return uc.repo.GetOldPosts(ctx, userID, cursor, limit, filters)
	}, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get old posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int, filters dto.FeedFilters) (*dto.PopularPostsPage, error) {
	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get popular posts: %w", err)
	}
	filters.AccessibleTiers = tiers

	page, err := uc.getPopularPosts(ctx, func(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
		return uc.repo.GetPopularPosts(ctx, userID, cursor, limit, filters)
	}, userID, cursor, limit)
	if err != nil {
		return nil, mapRepoError("get popular posts", err)
	}
	return page, nil
}

func (uc *ContentUsecase) GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	authorID, err := uc.getAuthorIDByUsername(ctx, authorUsername)
	if err != nil {
		return nil, err
	}

	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user new posts: %w", err)
	}

	page, err := uc.getUserTimedPosts(
		ctx,
		uc.repo.GetUserNewPosts,
		userID,
		authorID,
		cursor,
		tiers,
		limit,
	)
	if err != nil {
		return nil, mapRepoError("get user new posts", err)
	}

	return page, nil
}

func (uc *ContentUsecase) GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	authorID, err := uc.getAuthorIDByUsername(ctx, authorUsername)
	if err != nil {
		return nil, err
	}

	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user old posts: %w", err)
	}

	page, err := uc.getUserTimedPosts(
		ctx,
		uc.repo.GetUserOldPosts,
		userID,
		authorID,
		cursor,
		tiers,
		limit,
	)
	if err != nil {
		return nil, mapRepoError("get user old posts", err)
	}

	return page, nil
}

func (uc *ContentUsecase) GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.PopularPostsCursor, limit int) (*dto.PopularPostsPage, error) {
	authorID, err := uc.getAuthorIDByUsername(ctx, authorUsername)
	if err != nil {
		return nil, err
	}

	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user popular posts: %w", err)
	}

	page, err := uc.getUserPopularPosts(
		ctx,
		uc.repo.GetUserPopularPosts,
		userID,
		authorID,
		cursor,
		tiers,
		limit,
	)
	if err != nil {
		return nil, mapRepoError("get user popular posts", err)
	}

	return page, nil
}

func (uc *ContentUsecase) getUserTimedPosts(ctx context.Context, method getUserTimedPostsFunc, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.TimedPostsCursor, tiers []uuid.UUID, limit int) (*dto.TimedPostsPage, error) {
	posts, err := method(ctx, userID, authorID, cursor, tiers, limit+1)
	if err != nil {
		return nil, err
	}

	filteredPosts, err := uc.enrichPostsAuthorsInfo(ctx, posts)
	if err != nil {
		return nil, err
	}

	cursorOf := func(p *dto.PostPreview) dto.TimedPostsCursor {
		return dto.TimedPostsCursor{
			PublishedOrUpdatedAt: *p.PublishedOrUpdatedAt,
			PostID:               p.ID,
		}
	}

	page := feed.Paginate(
		filteredPosts,
		limit,
		cursorOf,
	)

	if len(posts) > limit && len(filteredPosts) <= limit {
		next := cursorOf(posts[len(posts)-1])
		page.Next = &next
	}

	return (*dto.TimedPostsPage)(page), nil
}

func (uc *ContentUsecase) getUserPopularPosts(ctx context.Context, method getUserPopularPostsFunc, userID *uuid.UUID, authorID uuid.UUID, cursor *dto.PopularPostsCursor, tiers []uuid.UUID, limit int) (*dto.PopularPostsPage, error) {
	posts, err := method(ctx, userID, authorID, cursor, tiers, limit+1)
	if err != nil {
		return nil, err
	}

	filteredPosts, err := uc.enrichPostsAuthorsInfo(ctx, posts)
	if err != nil {
		return nil, err
	}

	cursorOf := func(p *dto.PostPreview) dto.PopularPostsCursor {
		return dto.PopularPostsCursor{
			Likes:       p.LikesCount,
			PublishedAt: *p.PublishedOrUpdatedAt,
			PostID:      p.ID,
		}
	}

	page := feed.Paginate(
		filteredPosts,
		limit,
		cursorOf,
	)

	if len(posts) > limit && len(filteredPosts) <= limit {
		next := cursorOf(posts[len(posts)-1])
		page.Next = &next
	}

	return (*dto.PopularPostsPage)(page), nil
}

func (uc *ContentUsecase) getTimedPosts(ctx context.Context, method getTimedPostsFunc, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error) {
	posts, err := method(ctx, userID, cursor, limit+1)
	if err != nil {
		return nil, err
	}

	filteredPosts, err := uc.enrichPostsAuthorsInfo(ctx, posts)
	if err != nil {
		return nil, err
	}

	cursorOf := func(p *dto.PostPreview) dto.TimedPostsCursor {
		return dto.TimedPostsCursor{
			PublishedOrUpdatedAt: *p.PublishedOrUpdatedAt,
			PostID:               p.ID,
		}
	}

	page := feed.Paginate(
		filteredPosts,
		limit,
		cursorOf,
	)

	if len(posts) > limit && len(filteredPosts) <= limit {
		next := cursorOf(posts[len(posts)-1])
		page.Next = &next
	}

	return (*dto.TimedPostsPage)(page), nil
}

func (uc *ContentUsecase) getPopularPosts(ctx context.Context, method getPopularPostsFunc, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) (*dto.PopularPostsPage, error) {
	posts, err := method(ctx, userID, cursor, limit+1)
	if err != nil {
		return nil, err
	}

	filteredPosts, err := uc.enrichPostsAuthorsInfo(ctx, posts)
	if err != nil {
		return nil, err
	}

	cursorOf := func(p *dto.PostPreview) dto.PopularPostsCursor {
		return dto.PopularPostsCursor{
			Likes:       p.LikesCount,
			PublishedAt: *p.PublishedOrUpdatedAt,
			PostID:      p.ID,
		}
	}

	page := feed.Paginate(
		filteredPosts,
		limit,
		cursorOf,
	)

	if len(posts) > limit && len(filteredPosts) <= limit {
		next := cursorOf(posts[len(posts)-1])
		page.Next = &next
	}

	return (*dto.PopularPostsPage)(page), nil
}

func (uc *ContentUsecase) UpdatePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID, p dto.PostRequest, lastUpdatedAt time.Time) error {
	if userID == nil {
		return fmt.Errorf("%s: %w", "update post (unauthorized)", ErrUnauthorized)
	}

	prepared, err := uc.preparePostBody(p.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", "update post", err)
	}

	current, err := uc.repo.GetPostAccess(ctx, userID, postID)
	if err != nil {
		return mapRepoError("update post", err)
	}
	access, err := uc.buildAccess(ctx, *userID, p, current, time.Now())
	if err != nil {
		return mapRepoError("update post", err)
	}

	post := models.Post{
		ID:           postID,
		Title:        p.Title,
		Body:         prepared.body,
		SearchText:   prepared.searchText,
		Status:       p.Status,
		Access:       access,
		Attachments:  prepared.attachments,
		CoverMediaID: p.CoverID.Value,
		CoverSet:     p.CoverID.Set,
	}

	keys, err := uc.repo.UpdatePost(ctx, userID, post, lastUpdatedAt)
	if err != nil {
		return mapRepoError("update post", err)
	}

	if post.Status == "published" {
		uc.registerAuthorPost(ctx, *userID, postID)
	}
	uc.deleteDetachedMedia(ctx, keys)

	return nil
}

func (uc *ContentUsecase) DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error {
	if userID == nil {
		return fmt.Errorf("%s: %w", "delete post (unauthorized)", ErrUnauthorized)
	}

	keys, err := uc.repo.DeletePost(ctx, userID, postID)
	if err != nil {
		return mapRepoError("delete post", err)
	}

	uc.deleteDetachedMedia(ctx, keys)

	return nil
}

func (uc *ContentUsecase) LikePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error) {
	if userID == nil {
		return 0, fmt.Errorf("%s: %w", "like post (unauthorized)", ErrUnauthorized)
	}

	tiers, err := uc.accessibleTiers(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("like post: %w", err)
	}

	likes, err := uc.repo.LikePost(ctx, userID, tiers, postID)
	if err != nil {
		return 0, mapRepoError("like post", err)
	}
	return likes, nil
}

func (uc *ContentUsecase) DeletePostLike(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error) {
	if userID == nil {
		return 0, fmt.Errorf("%s: %w", "unlike post (unauthorized)", ErrUnauthorized)
	}
	likes, err := uc.repo.DeletePostLike(ctx, userID, postID)
	if err != nil {
		return 0, mapRepoError("delete like", err)
	}
	return likes, nil
}

type preparedPostBody struct {
	body        string
	searchText  string
	attachments []uuid.UUID
}

func (uc *ContentUsecase) preparePostBody(body string) (preparedPostBody, error) {
	clean, err := uc.sanitizeBody(body)
	if err != nil {
		return preparedPostBody{}, err
	}

	attachments, err := uc.extractAttachmentIDs(clean)
	if err != nil {
		return preparedPostBody{}, err
	}

	if len(attachments) == 0 && !sanitizer.HasText(clean) {
		return preparedPostBody{}, fmt.Errorf("sanitize body: %w: no text", ErrValidation)
	}

	searchText, err := uc.sanitizer.PlainText(clean)
	if err != nil {
		return preparedPostBody{}, fmt.Errorf("sanitize body: %w", ErrValidation)
	}

	return preparedPostBody{
		body:        clean,
		searchText:  searchText,
		attachments: attachments,
	}, nil
}

func (uc *ContentUsecase) sanitizeBody(body string) (string, error) {
	clean, err := uc.sanitizer.Sanitize(body)
	if err != nil {
		return "", fmt.Errorf("sanitize body: %w: %w", ErrValidation, err)
	}

	if !uc.validator.IsValidSanitizedPostBody(body, clean) {
		return "", fmt.Errorf("sanitize body: %w: sanitized body is too large", ErrValidation)
	}

	return clean, nil
}

func (uc *ContentUsecase) extractAttachmentIDs(body string) ([]uuid.UUID, error) {
	attachments, err := uc.sanitizer.AttachmentIDs(body)
	if err != nil {
		return nil, fmt.Errorf("extract attachments: %w: %w", ErrValidation, err)
	}

	if len(uniqueIDs(attachments)) > uc.attLimits.MaxPostAttachments {
		return nil, fmt.Errorf("extract attachments: %w: too many attachments", ErrValidation)
	}

	return attachments, nil
}

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	result := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func (uc *ContentUsecase) enrichPostsAuthorsInfo(ctx context.Context, posts []*dto.PostPreview) ([]*dto.PostPreview, error) {
	if len(posts) == 0 {
		return []*dto.PostPreview{}, nil
	}

	authorIDs := make([]uuid.UUID, 0, len(posts))
	filteredPosts := make([]*dto.PostPreview, 0, len(posts))
	seen := make(map[uuid.UUID]struct{}, len(posts))

	for _, post := range posts {
		if post == nil {
			uc.logger.WarnContext(ctx, "enrich posts authors: nil post")
			continue
		}

		authorID := post.Author.ID

		if authorID == uuid.Nil {
			uc.logger.WarnContext(ctx, "enrich posts authors: empty author ID", "post_id", post.ID)
			continue
		}

		filteredPosts = append(filteredPosts, post)

		if _, exists := seen[authorID]; exists {
			continue
		}

		seen[authorID] = struct{}{}
		authorIDs = append(authorIDs, authorID)
	}

	authors, err := uc.getAuthorsInfo(ctx, authorIDs...)
	if err != nil {
		return nil, fmt.Errorf("enrich posts authors: %w", err)
	}

	result := make([]*dto.PostPreview, 0, len(filteredPosts))
	for _, post := range filteredPosts {
		author, ok := authors[post.Author.ID]
		if !ok {
			uc.logger.WarnContext(ctx, "enrich posts authors: author not found", "author_id", post.Author.ID)
			continue
		}

		post.Author = *author
		result = append(result, post)
	}

	return result, nil
}

func (uc *ContentUsecase) getAuthorsInfo(ctx context.Context, ids ...uuid.UUID) (map[uuid.UUID]*dto.AuthorResponse, error) {
	result := make(map[uuid.UUID]*dto.AuthorResponse, len(ids))
	if len(ids) == 0 {
		return result, nil
	}

	users, err := uc.identity.GetUsers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get post authors user info: %w", err)
	}

	for _, id := range ids {
		user, ok := users[id]
		if !ok {
			continue
		}

		result[id] = &dto.AuthorResponse{
			ID:        user.ID,
			Username:  user.Username,
			Nickname:  user.Nickname,
			AvatarUrl: emptyStringToNil(user.AvatarURL),
		}
	}

	return result, nil
}

func (uc *ContentUsecase) getAuthorIDByUsername(ctx context.Context, username string) (uuid.UUID, error) {
	user, err := uc.identity.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, identitycontracts.ErrUserNotFound) {
			return uuid.Nil, fmt.Errorf("get user by username: %w", ErrNotFound)
		}
		if errors.Is(err, identitycontracts.ErrInvalidUsername) {
			return uuid.Nil, fmt.Errorf("get user by username: %w", ErrValidation)
		}

		return uuid.Nil, fmt.Errorf("get user by username: %w", err)
	}

	if user.ID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("get user by username: identity returned empty user ID for username %s", username)
	}

	return user.ID, nil
}

func emptyStringToNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (uc *ContentUsecase) buildAccess(ctx context.Context, authorID uuid.UUID, p dto.PostRequest, current *models.PostAccess, now time.Time) (models.PostAccess, error) {
	access := models.PostAccess{Schedule: []models.AccessStage{}}
	if current != nil {
		access = *current
	}
	if p.MinTierID.Set {
		access.MinTierID = p.MinTierID.Value
	}
	if p.AccessSchedule.Set {
		access.Schedule = []models.AccessStage{}
		if p.AccessSchedule.Value != nil { // null трактуем как []
			for _, s := range *p.AccessSchedule.Value {
				access.Schedule = append(access.Schedule, models.AccessStage{
					StartsAt:  s.StartsAt.UTC().Truncate(time.Microsecond),
					MinTierID: s.MinTierID,
				})
			}
		}
		sort.Slice(access.Schedule, func(i, j int) bool {
			return access.Schedule[i].StartsAt.Before(access.Schedule[j].StartsAt)
		})
	}
	if p.PublicationEndsAt.Set {
		access.PublicationEndsAt = nil
		if v := p.PublicationEndsAt.Value; v != nil {
			t := v.UTC().Truncate(time.Microsecond)
			access.PublicationEndsAt = &t
		}
	}

	if err := validateAccessDates(access, p.Status, now); err != nil {
		return models.PostAccess{}, err
	}
	if err := uc.checkTiers(ctx, authorID, access, current); err != nil {
		return models.PostAccess{}, err
	}
	return access, nil
}

func validateAccessDates(a models.PostAccess, status string, now time.Time) error {
	end := a.PublicationEndsAt
	if end != nil && status == "published" && !end.After(now) {
		return models.ErrInvalidPublicationEnd
	}
	for _, s := range a.Schedule {
		if end != nil && !s.StartsAt.Before(*end) {
			return models.ErrInvalidAccessSchedule
		}
	}
	return nil
}

func (uc *ContentUsecase) checkTiers(ctx context.Context, authorID uuid.UUID, next models.PostAccess, current *models.PostAccess) error {
	ids := make([]uuid.UUID, 0, len(next.Schedule)+1)
	seen := map[uuid.UUID]struct{}{}
	add := func(id *uuid.UUID) {
		if id == nil {
			return
		}
		if _, ok := seen[*id]; !ok {
			seen[*id] = struct{}{}
			ids = append(ids, *id)
		}
	}
	add(next.MinTierID)
	for _, s := range next.Schedule {
		add(s.MinTierID)
	}
	if len(ids) == 0 {
		return nil
	}

	res, err := uc.monetization.ValidateTiers(ctx, authorID, ids)
	if err != nil {
		return fmt.Errorf("validate tiers: %w", fmt.Errorf("%w: %w", validator.ErrValidation, err))
	}
	byID := make(map[uuid.UUID]monetizationcontracts.TierValidation, len(res))
	for _, t := range res {
		byID[t.TierID] = t
	}
	for _, id := range ids {
		if t, ok := byID[id]; !ok || !t.BelongsToAuthor {
			return models.ErrInvalidMinTier
		}
	}

	archived := func(id uuid.UUID) bool { return byID[id].Status == monetizationcontracts.TierStatusArchived }

	if next.MinTierID != nil && archived(*next.MinTierID) &&
		(current == nil || current.MinTierID == nil || *current.MinTierID != *next.MinTierID) {
		return models.ErrPostTierArchived
	}
	for _, s := range next.Schedule {
		if s.MinTierID == nil || !archived(*s.MinTierID) {
			continue
		}
		if current == nil || !current.HasStage(s.StartsAt, *s.MinTierID) {
			return models.ErrPostTierArchived
		}
	}
	return nil
}

func (uc *ContentUsecase) postAccessRestriction(ctx context.Context, userID *uuid.UUID, postID, authorID uuid.UUID) (*monetizationcontracts.AccessDecision, error) {
	requirements, err := uc.repo.GetPostAccessRequirements(ctx, []uuid.UUID{postID})
	if err != nil {
		return nil, fmt.Errorf("get post access requirements: %w", err)
	}

	requiredTierID := requirements[postID]
	if requiredTierID == nil {
		return nil, nil
	}

	decisions, err := uc.monetization.CheckAccess(
		ctx,
		userID,
		[]monetizationcontracts.AccessQuery{
			{
				PostID:         postID,
				AuthorID:       authorID,
				RequiredTierID: *requiredTierID,
			},
		},
		true,
	)
	if err != nil {
		return nil, fmt.Errorf("check post access: %w", err)
	}

	decision, ok := decisions[postID]
	if !ok {
		return nil, fmt.Errorf(
			"check post access: monetization returned no decision for post %s",
			postID,
		)
	}

	return &decision, nil
}
