package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

const (
	subscriptionTierStatusOpen     = models.TierStatusOpen
	subscriptionTierStatusArchived = models.TierStatusArchived

	accessCurrency    = "RUB"
	paymentStatusPaid = string(models.StatusPaid)
)

func (uc *MonetizationUsecase) CreateSubscriptionTier(ctx context.Context, authorID uuid.UUID, req dto.CreateSubscriptionTierRequest) (*dto.SubscriptionTier, error) {
	if err := uc.checkActiveAuthor(ctx, authorID, "create subscription tier"); err != nil {
		return nil, err
	}

	tier, err := uc.repo.CreateSubscriptionTier(ctx, authorID, req)
	if err != nil {
		return nil, mapRepoError("create subscription tier", err)
	}
	if tier == nil || tier.ID == uuid.Nil {
		return nil, mapRepoError("create subscription tier", errors.New("repository returned nil tier"))
	}
	if err := uc.checkActiveAuthor(ctx, authorID, "create subscription tier"); err != nil {
		return nil, err
	}

	return &dto.SubscriptionTier{
		ID:          tier.ID,
		Name:        tier.Name,
		Description: tier.Description,
		PriceMinor:  tier.PriceMinor,
		Currency:    tier.Currency,
		Status:      subscriptionTierStatusOpen,
	}, nil
}

func (uc *MonetizationUsecase) UpdateSubscriptionTier(ctx context.Context, authorID, tierID uuid.UUID, req dto.UpdateSubscriptionTierRequest) (*dto.SubscriptionTier, error) {
	if err := uc.checkActiveAuthor(ctx, authorID, "update subscription tier"); err != nil {
		return nil, err
	}

	tier, err := uc.repo.UpdateSubscriptionTier(ctx, authorID, tierID, req)
	if err != nil {
		return nil, mapRepoError("update subscription tier", err)
	}
	if tier == nil || tier.ID == uuid.Nil {
		return nil, mapRepoError("update subscription tier", errors.New("repository returned nil tier"))
	}
	if err := uc.checkActiveAuthor(ctx, authorID, "update subscription tier"); err != nil {
		return nil, err
	}

	status := subscriptionTierStatusOpen
	if tier.ArchivedAt != nil {
		status = subscriptionTierStatusArchived
	}

	return &dto.SubscriptionTier{
		ID:          tier.ID,
		Name:        tier.Name,
		Description: tier.Description,
		PriceMinor:  tier.PriceMinor,
		Currency:    tier.Currency,
		Status:      status,
	}, nil
}

func (uc *MonetizationUsecase) GetMySubscriptionTiers(ctx context.Context, authorID uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) (*dto.SubscriptionTierPage, error) {
	tiers, err := uc.repo.GetSubscriptionTiers(ctx, authorID, cursor, limit+1)
	if err != nil {
		return nil, mapRepoError("get my subscription tiers", err)
	}

	page := feed.Paginate(tiers, limit, func(tier *models.SubscriptionTier) dto.SubscriptionTierCursor {
		return dto.SubscriptionTierCursor{
			PriceMinor: tier.PriceMinor,
			TierID:     tier.ID,
		}
	})

	result := &dto.SubscriptionTierPage{
		Items: make([]*dto.SubscriptionTier, 0, len(page.Items)),
		Next:  page.Next,
	}
	for _, tier := range page.Items {
		status := subscriptionTierStatusOpen
		if tier.ArchivedAt != nil {
			status = subscriptionTierStatusArchived
		}

		result.Items = append(result.Items, &dto.SubscriptionTier{
			ID:          tier.ID,
			Name:        tier.Name,
			Description: tier.Description,
			PriceMinor:  tier.PriceMinor,
			Currency:    tier.Currency,
			Status:      status,
		})
	}

	return result, nil
}

func (uc *MonetizationUsecase) GetSubscriptionOptions(ctx context.Context, readerID, authorID uuid.UUID, postID *uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) (*dto.SubscriptionTierPage, error) {
	if err := uc.checkActiveAuthor(ctx, authorID, "get subscription options"); err != nil {
		return nil, err
	}

	tiers, current, err := uc.repo.GetSubscriptionOptions(ctx, readerID, authorID, postID, cursor, limit+1)
	if err != nil {
		return nil, mapRepoError("get subscription options", err)
	}
	if err := uc.checkActiveAuthor(ctx, authorID, "get subscription options"); err != nil {
		return nil, err
	}

	page := feed.Paginate(tiers, limit, func(tier *models.SubscriptionTier) dto.SubscriptionTierCursor {
		return dto.SubscriptionTierCursor{
			PriceMinor: tier.PriceMinor,
			TierID:     tier.ID,
		}
	})
	result := &dto.SubscriptionTierPage{
		Items: make([]*dto.SubscriptionTier, 0, len(page.Items)),
		Next:  page.Next,
	}

	if current != nil {
		result.CurrentSubscription = &dto.CurrentSubscription{
			ID: current.ID,
			Tier: dto.SubscriptionTierReference{
				ID:     current.TierID,
				Name:   current.TierName,
				Status: current.TierStatus,
			},
			PriceMinor:   current.PriceMinor,
			Currency:     current.Currency,
			PeriodEndsAt: current.PeriodEndsAt,
		}
	}

	for _, tier := range page.Items {
		result.Items = append(result.Items, &dto.SubscriptionTier{
			ID:          tier.ID,
			Name:        tier.Name,
			Description: tier.Description,
			PriceMinor:  tier.PriceMinor,
			Currency:    tier.Currency,
		})
	}

	return result, nil
}

func (uc *MonetizationUsecase) CreateSubscription(ctx context.Context, readerID uuid.UUID, req dto.CreateSubscriptionRequest) (*dto.SubscriptionPurchaseResult, error) {
	if readerID == req.AuthorID {
		return nil, mapRepoError("create subscription", models.ErrSelfSubscription)
	}
	provider := uc.paymentProvider.Name()
	users, err := uc.identity.GetUsers(ctx, []uuid.UUID{req.AuthorID, readerID})
	if err != nil {
		return nil, fmt.Errorf("create subscription: get users: %w", err)
	}
	reader, author := users[readerID], users[req.AuthorID]
	if reader == nil || author == nil || author.Status != "active" {
		return nil, ErrNotFound
	}

	expiresAt := time.Now().Add(15 * time.Minute)
	subscription, order, err := uc.repo.CreateSubscriptionWithPayment(ctx, dto.CreateSubscriptionWithPayment{
		ReaderUsername:         reader.Username,
		ReaderNickname:         reader.Nickname,
		ReaderID:               readerID,
		AuthorID:               req.AuthorID,
		Action:                 req.Action,
		TierID:                 req.TierID,
		ExpectedSubscriptionID: req.ExpectedSubscriptionID,
		ExpectedCurrentTierID:  req.ExpectedCurrentTierID,
		ExpectedPriceMinor:     req.ExpectedPriceMinor,
		PostID:                 req.PostID,
		RequestKey:             req.RequestKey,
		Provider:               provider,
		SavePaymentMethod:      req.SavePaymentMethod,
		ExpiresAt:              &expiresAt,
	})
	if err != nil {
		return nil, mapRepoError("create subscription", err)
	}
	if subscription == nil || subscription.ID == uuid.Nil || order == nil || order.ID == uuid.Nil {
		return nil, errors.New("create subscription: repository returned incomplete purchase")
	}

	payment, err := uc.Pay(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("pay subscription: %w", err)
	}
	result := &dto.SubscriptionPurchaseResult{
		PaymentOrderID:  payment.PaymentOrderID,
		Status:          payment.Status,
		ConfirmationURL: payment.ConfirmationURL,
	}
	if payment.Status != paymentStatusPaid {
		if payment.Status == string(models.StatusFailed) || payment.Status == string(models.StatusCanceled) {
			if err := uc.repo.FailSubscriptionPurchase(ctx, order.ID); err != nil {
				return nil, mapRepoError("fail subscription purchase", err)
			}
			return nil, mapRepoError("subscription payment failed", models.ErrSubscriptionPaymentFailed)
		}
		if payment.Status == string(models.StatusPending) || payment.Status == string(models.StatusProcessing) {
			return result, nil
		}
		return nil, fmt.Errorf("subscription payment did not complete: %s", payment.Status)
	}

	subscription, err = uc.activatePaidSubscription(ctx, subscription.ID, req.AuthorID, order.ID)
	if err != nil {
		return nil, err
	}

	result.CurrentSubscription = &dto.CurrentSubscription{
		ID: subscription.ID,
		Tier: dto.SubscriptionTierReference{
			ID:     subscription.TierID,
			Name:   subscription.TierName,
			Status: subscription.TierStatus,
		},
		PriceMinor:   subscription.PriceMinor,
		Currency:     subscription.Currency,
		PeriodEndsAt: subscription.PeriodEndsAt,
	}
	return result, nil
}

func (uc *MonetizationUsecase) activatePaidSubscription(ctx context.Context, subscriptionID, authorID, orderID uuid.UUID) (*models.CurrentSubscription, error) {
	subscription, err := uc.repo.ActivateSubscription(ctx, orderID)
	if err != nil {
		return nil, uc.compensatePaidSubscription(
			ctx,
			subscriptionID,
			orderID,
			"subscription_activation_failed",
			mapRepoError("activate subscription", err),
		)
	}
	if subscription == nil || subscription.ID == uuid.Nil {
		return nil, uc.compensatePaidSubscription(
			ctx,
			subscriptionID,
			orderID,
			"subscription_activation_failed",
			errors.New("activate subscription: repository returned empty subscription"),
		)
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "create subscription"); err != nil {
		return nil, uc.compensatePaidSubscription(ctx, subscription.ID, orderID, "author_unavailable", err)
	}

	return subscription, nil
}

func (uc *MonetizationUsecase) RenewSubscriptions(ctx context.Context, limit int) (int, error) {
	renewals, err := uc.repo.CreateSubscriptionRenewalOrders(ctx, uc.paymentProvider.Name(), limit)
	if err != nil {
		return 0, mapRepoError("create subscription renewals", err)
	}
	completed := 0
	var failures []error
	for _, renewal := range renewals {
		if renewal.Paid {
			if _, err := uc.activatePaidSubscription(ctx, renewal.SubscriptionID, renewal.AuthorID, renewal.OrderID); err != nil {
				failures = append(failures, err)
				continue
			}
			completed++
			continue
		}
		if err := uc.checkActiveAuthor(ctx, renewal.AuthorID, "renew subscription"); err != nil {
			failures = append(failures, err)
			continue
		}
		payment, err := uc.Pay(ctx, renewal.OrderID)
		if err != nil {
			failures = append(failures, fmt.Errorf("pay subscription renewal %s: %w", renewal.OrderID, err))
			continue
		}
		switch models.PaymentOrderStatus(payment.Status) {
		case models.StatusPaid:
			if _, err := uc.activatePaidSubscription(ctx, renewal.SubscriptionID, renewal.AuthorID, renewal.OrderID); err != nil {
				failures = append(failures, err)
				continue
			}
			completed++
		case models.StatusFailed, models.StatusCanceled:
			if err := uc.repo.FailSubscriptionPurchase(ctx, renewal.OrderID); err != nil {
				failures = append(failures, mapRepoError("fail subscription renewal", err))
			}
		}
	}
	return completed, errors.Join(failures...)
}

func (uc *MonetizationUsecase) compensatePaidSubscription(ctx context.Context, subscriptionID, orderID uuid.UUID, reason string, cause error) error {
	cancelErr := uc.repo.CancelSubscription(ctx, subscriptionID)
	refundErr := uc.paymentRepo.RefundPaidOrder(ctx, orderID, reason)
	return fmt.Errorf("compensate subscription purchase: %w", errors.Join(cause, cancelErr, refundErr))
}

func (uc *MonetizationUsecase) checkActiveAuthor(ctx context.Context, authorID uuid.UUID, operation string) error {
	users, err := uc.identity.GetUsers(ctx, []uuid.UUID{authorID})
	if err != nil {
		return fmt.Errorf("%s author lookup: %w", operation, err)
	}
	if author, ok := users[authorID]; !ok || author == nil || author.Status != "active" {
		return ErrNotFound
	}

	return nil
}

func (uc *MonetizationUsecase) CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []dto.AccessQuery, includeRestriction bool) ([]dto.AccessDecision, error) {
	tierIDs := make([]uuid.UUID, 0, len(queries))
	authorIDs := make([]uuid.UUID, 0, len(queries))
	for _, q := range queries {
		tierIDs = append(tierIDs, q.RequiredTierID)
		authorIDs = append(authorIDs, q.AuthorID)
	}

	tiers, err := uc.repo.GetSubscriptionTiersByIDs(ctx, tierIDs)
	if err != nil {
		return nil, mapRepoError("check access: get tiers", err)
	}

	var subs map[uuid.UUID]*models.CurrentSubscription
	if viewerID != nil && *viewerID != uuid.Nil {
		if subs, err = uc.repo.GetActiveSubscriptions(ctx, *viewerID, authorIDs); err != nil {
			return nil, mapRepoError("check access: get subscriptions", err)
		}
	}

	decisions := make([]dto.AccessDecision, 0, len(queries))
	for _, q := range queries {
		decision := dto.AccessDecision{PostID: q.PostID}

		tier, ok := tiers[q.RequiredTierID]
		if !ok || tier.AuthorID != q.AuthorID {
			decisions = append(decisions, decision)
			continue
		}

		if viewerID != nil && *viewerID == q.AuthorID {
			decision.Allowed = true
			decisions = append(decisions, decision)
			continue
		}

		current := subs[q.AuthorID]
		if current != nil && current.PriceMinor >= tier.PriceMinor {
			decision.Allowed = true
			decisions = append(decisions, decision)
			continue
		}

		if includeRestriction {
			restriction, err := uc.buildRestriction(ctx, tier, current)
			if err != nil {
				return nil, err
			}
			decision.Restriction = restriction
		}
		decisions = append(decisions, decision)
	}

	return decisions, nil
}

func (uc *MonetizationUsecase) ListAccessibleTiers(ctx context.Context, viewerID *uuid.UUID) ([]uuid.UUID, error) {
	if viewerID == nil || *viewerID == uuid.Nil {
		return []uuid.UUID{}, nil
	}

	tierIDs, err := uc.repo.ListAccessibleTiers(ctx, *viewerID)
	if err != nil {
		return nil, mapRepoError("list accessible tiers", err)
	}

	return tierIDs, nil
}

func (uc *MonetizationUsecase) buildRestriction(ctx context.Context, required *models.SubscriptionTier, current *models.CurrentSubscription) (*dto.AccessRestriction, error) {
	var currentPrice *int64
	if current != nil {
		currentPrice = &current.PriceMinor
	}

	lowest, err := uc.repo.GetLowestOpenTierPrice(ctx, required.AuthorID, required.PriceMinor, currentPrice)
	if err != nil {
		return nil, mapRepoError("check access: get lowest price", err)
	}

	status := dto.TierStatusOpen
	if required.ArchivedAt != nil {
		status = dto.TierStatusArchived
	}

	restriction := &dto.AccessRestriction{
		RequiredTier:              dto.SubscriptionTierReference{ID: required.ID, Name: required.Name, Status: status},
		LowestAvailablePriceMinor: lowest,
		Currency:                  accessCurrency,
	}
	if current != nil {
		restriction.CurrentTier = &dto.SubscriptionTierReference{ID: current.TierID, Name: current.TierName}
	}

	switch {
	case lowest == nil:
		restriction.Reason = dto.ReasonNoEligibleTier
	case current == nil:
		restriction.Reason = dto.ReasonSubscriptionRequired
	default:
		restriction.Reason = dto.ReasonUpgradeRequired
	}

	return restriction, nil
}

func (uc *MonetizationUsecase) ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]dto.TierValidation, error) {
	tiers, err := uc.repo.GetSubscriptionTiersByIDs(ctx, tierIDs)
	if err != nil {
		return nil, mapRepoError("validate tiers: get tiers", err)
	}

	result := make([]dto.TierValidation, 0, len(tierIDs))
	for _, id := range tierIDs {
		item := dto.TierValidation{TierID: id}
		if tier, ok := tiers[id]; ok && tier.AuthorID == authorID {
			item.BelongsToAuthor = true
			item.Status = dto.TierStatusOpen
			if tier.ArchivedAt != nil {
				item.Status = dto.TierStatusArchived
			}
		}
		result = append(result, item)
	}

	return result, nil
}
