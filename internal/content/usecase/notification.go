package usecase

import (
	"context"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/google/uuid"
)

func (uc *ContentUsecase) GetNotificationPosts(ctx context.Context, viewerID uuid.UUID, ids []uuid.UUID) ([]*dto.NotificationPost, error) {
	posts := make([]*dto.NotificationPost, 0, len(ids))
	if len(ids) == 0 {
		return posts, nil
	}

	uniqueIDs := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))

	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}

		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}

	candidates, err := uc.repo.GetNotificationPostCandidates(ctx, uniqueIDs)
	if err != nil {
		return nil, fmt.Errorf("get notification post candidates: %w", err)
	}

	byID := make(map[uuid.UUID]*models.NotificationPostCandidate, len(candidates))
	for _, candidate := range candidates {
		if candidate != nil {
			byID[candidate.ID] = candidate
		}
	}

	queries := make([]monetizationcontracts.AccessQuery, 0, len(uniqueIDs))
	pendings := make(map[uuid.UUID]*dto.NotificationPost, len(uniqueIDs))

	for _, id := range uniqueIDs {
		candidate := byID[id]
		if candidate == nil || candidate.Status != "published" || !candidate.Live {
			continue
		}

		post := &dto.NotificationPost{
			ID:    candidate.ID,
			Title: candidate.Title,
		}
		posts = append(posts, post)

		if candidate.AuthorID == viewerID || candidate.RequiredTierID == nil {
			continue
		}

		pendings[candidate.ID] = post
		queries = append(queries, monetizationcontracts.AccessQuery{
			PostID:         candidate.ID,
			AuthorID:       candidate.AuthorID,
			RequiredTierID: *candidate.RequiredTierID,
		})
	}

	if len(queries) == 0 {
		return posts, nil
	}

	if uc.monetization == nil {
		for _, post := range pendings {
			post.Locked = true
		}

		return posts, nil
	}

	decisions, err := uc.monetization.CheckAccess(ctx, &viewerID, queries, true)
	if err != nil {
		return nil, fmt.Errorf("check notification posts access: %w", err)
	}

	for postID, post := range pendings {
		decision, ok := decisions[postID]
		if !ok {
			return nil, fmt.Errorf(
				"check notification posts access: monetization returned no decision for post %s",
				postID,
			)
		}

		if decision.Allowed {
			post.Locked = false
			post.RequiredTierName = nil
			continue
		}

		post.Locked = true

		if decision.Restriction == nil || decision.Restriction.RequiredTier.Name == "" {
			continue
		}

		tierName := decision.Restriction.RequiredTier.Name
		post.RequiredTierName = &tierName
	}

	return posts, nil
}
