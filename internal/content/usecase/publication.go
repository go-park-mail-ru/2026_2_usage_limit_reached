package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/google/uuid"
)

func (u *ContentUsecase) GetPublicationAudience(ctx context.Context, eventID uuid.UUID, after *uuid.UUID, limit int) ([]publication.AudienceRecipient, *uuid.UUID, error) {
	recipients, err := u.repo.GetPublicationAudience(ctx, eventID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}

	if len(recipients) <= limit {
		return recipients, nil, nil
	}

	return recipients[:limit], &recipients[limit-1].RecipientID, nil
}

func (u *ContentUsecase) CompletePublicationAudience(ctx context.Context, eventID uuid.UUID) error {
	return u.repo.CompletePublicationAudience(ctx, eventID)
}

type PostTx interface {
	CreatePost(context.Context, *uuid.UUID, models.Post) (uuid.UUID, error)
	UpdatePost(context.Context, *uuid.UUID, models.Post, time.Time) ([]string, error)
	LockFirstPublication(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	StartPublication(context.Context, uuid.UUID, uuid.UUID) (*models.Publication, error)
	SavePublicationRecipients(context.Context, uuid.UUID, []publication.AudienceRecipient) error
}

func (uc *ContentUsecase) createPost(ctx context.Context, userID *uuid.UUID, post models.Post) (uuid.UUID, error) {
	if post.Status != "published" {
		return uc.repo.CreatePost(ctx, userID, post)
	}

	var postID uuid.UUID
	err := uc.repo.WithinPostTx(ctx, func(tx PostTx) error {
		var err error
		postID, err = tx.CreatePost(ctx, userID, post)
		if err != nil {
			return err
		}

		return uc.publishPost(ctx, tx, postID, *userID)
	})
	if err != nil {
		return uuid.Nil, err
	}

	return postID, nil
}

func (uc *ContentUsecase) updatePost(ctx context.Context, userID *uuid.UUID, post models.Post, lastUpdatedAt time.Time) ([]string, error) {
	if post.Status != "published" {
		return uc.repo.UpdatePost(ctx, userID, post, lastUpdatedAt)
	}

	var keys []string
	err := uc.repo.WithinPostTx(ctx, func(tx PostTx) error {
		firstPublication, err := tx.LockFirstPublication(ctx, post.ID, *userID)
		if err != nil {
			return err
		}

		keys, err = tx.UpdatePost(ctx, userID, post, lastUpdatedAt)
		if err != nil || !firstPublication {
			return err
		}

		return uc.publishPost(ctx, tx, post.ID, *userID)
	})
	if err != nil {
		return nil, err
	}

	return keys, nil
}

func (uc *ContentUsecase) publishPost(ctx context.Context, tx PostTx, postID, authorID uuid.UUID) error {
	post, err := tx.StartPublication(ctx, postID, authorID)
	if err != nil {
		return err
	}

	err = uc.monetization.ResolvePublicationAudience(ctx, publication.ResolvePublicationAudienceRequest{
		AuthorID:       authorID,
		PublishedAt:    post.PublishedAt,
		RequiredTierID: post.RequiredTierID,
	}, func(recipients []publication.AudienceRecipient) error {
		return tx.SavePublicationRecipients(ctx, post.EventID, recipients)
	})
	if errors.Is(err, monetizationcontracts.ErrUnavailable) {
		return fmt.Errorf("%w: %w", ErrPublicationAudienceUnavailable, err)
	}
	if err != nil {
		return fmt.Errorf("resolve publication audience: %w", err)
	}

	return nil
}
