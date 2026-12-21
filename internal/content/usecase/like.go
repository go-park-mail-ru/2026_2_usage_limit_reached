package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/google/uuid"
)

const likesPageSize = 20

func (uc *ContentUsecase) ListLikes(ctx context.Context, userID *uuid.UUID, target dto.LikeTarget, cur *dto.LikeCursor) (*dto.LikesPage, error) {
	if cur != nil && cur.Target != target {
		return nil, ErrInvalidCursor
	}

	access, err := uc.commentPostAccess(ctx, userID, target.PostID)
	if err != nil {
		return nil, err
	}

	rows, err := uc.repo.ListLikes(ctx, target, *access, cur, likesPageSize+1)
	if errors.Is(err, models.ErrCommentAccessChanged) {
		access, err = uc.commentPostAccess(ctx, userID, target.PostID)
		if err != nil {
			return nil, err
		}
		rows, err = uc.repo.ListLikes(ctx, target, *access, cur, likesPageSize+1)
	}
	if err != nil {
		return nil, mapRepoError("list likes", err)
	}

	page := &dto.LikesPage{Items: make([]dto.Liker, 0, likesPageSize)}
	if len(rows) > likesPageSize {
		rows = rows[:likesPageSize]
		last := rows[len(rows)-1]
		page.Next = &dto.LikeCursor{Target: target, CreatedAt: last.CreatedAt, ID: last.ID}
	}
	if len(rows) == 0 {
		return page, nil
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	profiles, err := uc.identity.GetUsers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get liker profiles: %w", err)
	}

	for _, row := range rows {
		profile := profiles[row.UserID]
		if profile == nil {
			continue
		}

		item := dto.Liker{ID: row.UserID, Username: profile.Username, Nickname: profile.Nickname}
		if profile.AvatarURL != "" {
			item.AvatarURL = &profile.AvatarURL
		}
		page.Items = append(page.Items, item)
	}

	return page, nil
}
