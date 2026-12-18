package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
)

type PayoutRepository interface {
	GetPayoutMethod(ctx context.Context, authorID uuid.UUID) (*models.PayoutMethod, error)
	BindPayoutMethod(ctx context.Context, authorID uuid.UUID, gatewayID string, req dto.BindPayoutMethodRequest) error
	RevokePayoutMethod(ctx context.Context, authorID uuid.UUID) error
	GetAuthorBalance(ctx context.Context, authorID uuid.UUID) (*dto.AuthorBalance, error)
	CreatePayoutOrder(ctx context.Context, authorID uuid.UUID, gatewayID string, req dto.CreatePayoutRequest) (*models.PayoutOrder, error)
	StartPayout(ctx context.Context, id uuid.UUID) error
	CancelUnsentPayout(ctx context.Context, id uuid.UUID) error
	ClaimPayoutOrders(ctx context.Context, gatewayID string, limit int) ([]*models.PayoutOrder, error)
	UpdatePayout(ctx context.Context, update dto.PayoutUpdate) error
	ListPayoutOrders(ctx context.Context, authorID uuid.UUID, limit int) ([]*models.PayoutOrder, error)
}

func (uc *MonetizationUsecase) ConfigurePayouts(repo PayoutRepository, provider payoutprovider.Provider, cfg payoutprovider.Config) {
	uc.payoutRepo, uc.payoutProvider, uc.payoutConfig = repo, provider, cfg
}

func (uc *MonetizationUsecase) GetPayoutSettings(ctx context.Context, authorID uuid.UUID) (*dto.PayoutSettings, error) {
	if authorID == uuid.Nil {
		return nil, ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "get payout settings"); err != nil {
		return nil, err
	}

	method, err := uc.payoutRepo.GetPayoutMethod(ctx, authorID)
	if err != nil {
		return nil, mapRepoError("get payout method", err)
	}
	if method == nil {
		return nil, errors.New("empty payout method")
	}
	res := &dto.PayoutSettings{
		CommissionBPS:             uc.payoutConfig.CommissionBPS,
		MinPaymentMinor:           uc.validator.MinPaymentAmountMinor(),
		MinSubscriptionPriceMinor: uc.validator.MinSubscriptionTierPriceMinor(),
		MinWithdrawalMinor:        payoutprovider.MinAmountMinor,
		MaxWithdrawalMinor:        payoutprovider.MaxAmountMinor,
	}
	res.AccountID = uc.payoutConfig.GatewayID
	if method.GatewayID != nil && *method.GatewayID == uc.payoutConfig.GatewayID && method.Token != nil && method.ConsentAt != nil {
		res.MethodReady = true
		res.Last4, res.CardType, res.ConsentAt = method.Last4, method.CardType, method.ConsentAt
	}
	return res, nil
}

func (uc *MonetizationUsecase) BindPayoutMethod(ctx context.Context, authorID uuid.UUID, req dto.BindPayoutMethodRequest) error {
	if authorID == uuid.Nil {
		return ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "bind payout method"); err != nil {
		return err
	}

	if err := uc.payoutRepo.BindPayoutMethod(ctx, authorID, uc.payoutConfig.GatewayID, req); err != nil {
		return mapRepoError("bind payout method", err)
	}
	return nil
}

func (uc *MonetizationUsecase) RevokePayoutMethod(ctx context.Context, authorID uuid.UUID) error {
	if authorID == uuid.Nil {
		return ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "revoke payout method"); err != nil {
		return err
	}

	if err := uc.payoutRepo.RevokePayoutMethod(ctx, authorID); err != nil {
		return mapRepoError("revoke payout method", err)
	}
	return nil
}

func (uc *MonetizationUsecase) GetAuthorPayouts(ctx context.Context, authorID uuid.UUID, limit int) (*dto.PayoutListResponse, error) {
	if authorID == uuid.Nil {
		return nil, ErrValidation
	}

	if err := uc.checkActiveAuthor(ctx, authorID, "get author payouts"); err != nil {
		return nil, err
	}

	if _, err := uc.payoutRepo.GetPayoutMethod(ctx, authorID); err != nil {
		return nil, mapRepoError("get payout author", err)
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}
	orders, err := uc.payoutRepo.ListPayoutOrders(ctx, authorID, limit)
	if err != nil {
		return nil, mapRepoError("list author payouts", err)
	}
	result := &dto.PayoutListResponse{Items: make([]*dto.PayoutResponse, 0, len(orders))}
	for _, o := range orders {
		if o == nil {
			return nil, errors.New("empty payout order in list")
		}
		result.Items = append(result.Items, payoutResponse(o))
	}
	return result, nil
}

func (uc *MonetizationUsecase) ProcessAuthorPayouts(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, ErrValidation
	}
	orders, err := uc.payoutRepo.ClaimPayoutOrders(ctx, uc.payoutConfig.GatewayID, limit)
	if err != nil {
		return 0, mapRepoError("claim payout orders", err)
	}
	count := 0
	var failures []error
	for _, order := range orders {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		if order == nil {
			failures = append(failures, errors.New("empty payout order"))
			continue
		}
		done, err := uc.processAuthorPayout(ctx, order, limit)
		if err != nil {
			failures = append(failures, fmt.Errorf("process payout %s: %w", order.ID, err))
			continue
		}
		if done {
			count++
		}
	}
	return count, errors.Join(failures...)
}

func (uc *MonetizationUsecase) processAuthorPayout(ctx context.Context, order *models.PayoutOrder, limit int) (bool, error) {
	if order.GatewayID != uc.payoutConfig.GatewayID ||
		order.Token == nil ||
		*order.Token == "" ||
		order.AmountMinor < payoutprovider.MinAmountMinor ||
		order.AmountMinor > payoutprovider.MaxAmountMinor {
		return false, ErrValidation
	}
	var res *payoutprovider.Result
	var err error
	if order.ProviderPayoutID != nil {
		res, err = uc.payoutProvider.GetPayoutStatus(ctx, *order.ProviderPayoutID)
	} else if order.ProcessingStartedAt != nil && time.Since(*order.ProcessingStartedAt) >= providerIdempotencyRetention {
		res, err = uc.payoutProvider.FindPayout(ctx, order.ID, *order.ProcessingStartedAt, limit)
	} else {
		if order.ProcessingStartedAt == nil {
			if err := uc.checkActiveAuthor(ctx, order.AuthorID, "create author payout"); err != nil {
				if order.ProcessingStartedAt == nil && errors.Is(err, ErrNotFound) {
					if err := uc.payoutRepo.CancelUnsentPayout(ctx, order.ID); err != nil {
						return false, mapRepoError("cancel unsent payout", err)
					}
					return true, nil
				}
				return false, err
			}
		}
		if err := uc.payoutProvider.CheckGateway(ctx); err != nil {
			return false, err
		}
		if err := uc.payoutRepo.StartPayout(ctx, order.ID); err != nil {
			return false, mapRepoError("start payout", err)
		}
		res, err = uc.payoutProvider.CreatePayout(ctx, payoutprovider.Request{
			OrderID:     order.ID,
			AmountMinor: order.AmountMinor,
			Currency:    order.Currency,
			PayoutToken: *order.Token,
		})
		if err != nil {
			return false, err
		}
		if err := validatePayoutResult(order, res); err != nil {
			return false, err
		}
		if err := uc.payoutRepo.UpdatePayout(ctx, payoutUpdate(order, res, false)); err != nil {
			return false, mapRepoError("record created payout", err)
		}
		expected := *order
		expected.ProviderPayoutID = &res.ExternalID
		order = &expected
		res, err = uc.payoutProvider.GetPayoutStatus(ctx, res.ExternalID)
	}
	if errors.Is(err, paymentprovider.ErrSearchInProgress) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := validatePayoutResult(order, res); err != nil {
		return false, err
	}
	if err := uc.payoutRepo.UpdatePayout(ctx, payoutUpdate(order, res, true)); err != nil {
		return false, mapRepoError("apply confirmed payout", err)
	}
	return res.ProviderStatus == payoutprovider.StatusSucceeded || res.ProviderStatus == payoutprovider.StatusCanceled, nil
}

func validatePayoutResult(order *models.PayoutOrder, res *payoutprovider.Result) error {
	if res == nil {
		return errors.New("payout provider returned empty result")
	}
	if res.ProviderStatus == payoutprovider.StatusNotFound {
		return errors.New("payout outcome remains unknown")
	}
	if res.OrderID != order.ID ||
		res.ExternalID == "" ||
		res.AmountMinor != order.AmountMinor ||
		res.Currency != order.Currency ||
		res.ProviderStatus == "" {
		return ErrValidation
	}
	if order.ProviderPayoutID != nil && *order.ProviderPayoutID != res.ExternalID {
		return ErrConflict
	}
	if res.ProviderStatus == payoutprovider.StatusSucceeded && (res.CompletedAt == nil || res.CompletedAt.IsZero()) {
		return ErrValidation
	}
	return nil
}

func payoutUpdate(order *models.PayoutOrder, res *payoutprovider.Result, confirmed bool) dto.PayoutUpdate {
	return dto.PayoutUpdate{
		OrderID:        order.ID,
		ExternalID:     res.ExternalID,
		GatewayID:      order.GatewayID,
		AmountMinor:    res.AmountMinor,
		Currency:       res.Currency,
		ProviderStatus: res.ProviderStatus,
		CompletedAt:    res.CompletedAt,
		FailureReason:  res.FailureReason,
		Confirmed:      confirmed,
	}
}
