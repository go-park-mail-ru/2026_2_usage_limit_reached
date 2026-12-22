package usecase

import (
	"context"
	"errors"
	"time"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
)

const publicationPageTimeout = 5 * time.Second

type PublicationRepository interface {
	PublicationProgress(context.Context, uuid.UUID) (string, bool, error)
}

func (u *Usecase) processPublication(ctx context.Context, event models.NotificationEvent) error {
	for {
		cursor, completed, err := u.publicationRepo.PublicationProgress(ctx, event.ID)
		if err != nil {
			return err
		}
		if completed {
			return nil
		}

		recipients, next, err := u.content.GetPublicationAudience(ctx, event.ID, cursor)
		if errors.Is(err, contentcontract.ErrAudienceNotFound) {
			_, completed, checkErr := u.publicationRepo.PublicationProgress(ctx, event.ID)
			if checkErr != nil {
				return checkErr
			}
			if completed {
				return nil
			}
		}
		if err != nil {
			return err
		}

		var delivered []uuid.UUID
		var applied bool
		pageCtx, cancel := context.WithTimeout(ctx, publicationPageTimeout)
		err = u.tx.WithinTx(pageCtx, func(tx EventTx) error {
			var saveErr error
			delivered, applied, saveErr = tx.SavePublicationPage(pageCtx, event, cursor, next, recipients)
			return saveErr
		})
		cancel()
		if err != nil {
			return err
		}
		if applied && u.notifier != nil {
			for _, recipientID := range delivered {
				u.notifier.Notify(recipientID)
			}
		}
	}
}
