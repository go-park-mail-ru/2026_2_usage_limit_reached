package usecase

import (
	"context"
	"errors"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
)

type PublicationRepository interface {
	PublicationProcessed(context.Context, uuid.UUID) (bool, error)
}

func (u *Usecase) processPublication(ctx context.Context, event models.NotificationEvent) error {
	processed, err := u.publicationRepo.PublicationProcessed(ctx, event.ID)
	if err != nil || processed {
		return err
	}

	recipients, err := u.content.GetPublicationAudience(ctx, event.ID)
	if errors.Is(err, contentcontract.ErrAudienceNotFound) {
		processed, checkErr := u.publicationRepo.PublicationProcessed(ctx, event.ID)
		if checkErr != nil || processed {
			return checkErr
		}
	}

	if err != nil {
		return err
	}

	return u.tx.WithinTx(ctx, func(tx EventTx) error {
		return tx.InsertPublication(ctx, event, recipients)
	})
}
