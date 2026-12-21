package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/google/uuid"
)

func (u *MonetizationUsecase) ResolvePublicationAudience(ctx context.Context, authorID uuid.UUID, publishedAt time.Time, requiredTierID *uuid.UUID) ([]publication.AudienceRecipient, error) {
	if authorID == uuid.Nil || publishedAt.IsZero() || (requiredTierID != nil && *requiredTierID == uuid.Nil) {
		return nil, fmt.Errorf("resolve publication audience: %w", ErrValidation)
	}

	recipients, err := u.repo.ResolvePublicationAudience(ctx, authorID, publishedAt, requiredTierID)
	if err != nil {
		return nil, mapRepoError("resolve publication audience", err)
	}

	return recipients, nil
}
