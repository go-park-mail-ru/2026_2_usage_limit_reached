package usecase

import (
	"context"

	"github.com/google/uuid"
)

func (uc *ContentUsecase) CreatePostView(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error {
	if userID == nil {
		return ErrUnauthorized
	}

	if err := uc.repo.CreatePostView(ctx, *userID, postID); err != nil {
		return mapRepoError("create post view", err)
	}

	return nil
}
