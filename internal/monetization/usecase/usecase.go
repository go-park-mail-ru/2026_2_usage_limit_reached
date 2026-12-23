package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"

	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	paymentProvider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
)

var (
	ErrValidation = errors.New("validation error")
	ErrNotFound   = errors.New("not found")
	ErrForbidden  = errors.New("forbidden")
	ErrConflict   = errors.New("conflict")
)

type IdentityClient interface {
	GetUsers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*identitycontracts.UserInfo, error)
}

type MonetizationRepository interface {
	ResolvePublicationAudience(context.Context, uuid.UUID, time.Time, *uuid.UUID, func([]publication.AudienceRecipient) error) error

	UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error
	RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error
	GetSubscriptionAuthorByPayment(ctx context.Context, orderID uuid.UUID) (uuid.UUID, error)
	CreateSubscriptionRenewalOrders(ctx context.Context, provider string, limit int) ([]dto.SubscriptionRenewal, error)
	CreateDonationWithPayment(ctx context.Context, req dto.CreateDonationWithPayment) (*models.Donation, *models.PaymentOrder, error)
	GetReceivedDonations(ctx context.Context, authorID uuid.UUID, cursor *dto.DonationCursor, limit int) ([]*models.Donation, error)
	GetSentDonations(ctx context.Context, donorID uuid.UUID, cursor *dto.DonationCursor, limit int) ([]*models.Donation, error)
	GetSubscriptionTiers(ctx context.Context, authorID uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) ([]*models.SubscriptionTier, error)
	CreateSubscriptionTier(ctx context.Context, authorID uuid.UUID, req dto.CreateSubscriptionTierRequest) (*models.SubscriptionTier, error)
	UpdateSubscriptionTier(ctx context.Context, authorID, tierID uuid.UUID, req dto.UpdateSubscriptionTierRequest) (*models.SubscriptionTier, error)
	GetSubscriptionOptions(ctx context.Context, readerID, authorID uuid.UUID, postID *uuid.UUID, cursor *dto.SubscriptionTierCursor, limit int) ([]*models.SubscriptionTier, *models.CurrentSubscription, error)
	CreateSubscriptionWithPayment(ctx context.Context, req dto.CreateSubscriptionWithPayment) (*models.CurrentSubscription, *models.PaymentOrder, error)
	ActivateSubscription(ctx context.Context, paymentOrderID uuid.UUID) (*models.CurrentSubscription, error)
	FailSubscriptionPurchase(ctx context.Context, paymentOrderID uuid.UUID) error
	CancelSubscription(ctx context.Context, subscriptionID uuid.UUID) error
	GetPaymentMethodByIDForUser(ctx context.Context, userID, paymentMethodID uuid.UUID) (*models.PaymentMethod, error)
	GetSubscriptionTiersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*models.SubscriptionTier, error)
	GetActiveSubscriptions(ctx context.Context, readerID uuid.UUID, authorIDs []uuid.UUID) (map[uuid.UUID]*models.CurrentSubscription, error)
	ListAccessibleTiers(ctx context.Context, readerID uuid.UUID) ([]uuid.UUID, error)
	GetLowestOpenTierPrice(ctx context.Context, authorID uuid.UUID, minPrice int64, abovePrice *int64) (*int64, error)

	GetAuthorIncome(ctx context.Context, req dto.AuthorStatisticsRequest, groupBy string) (*dto.AuthorIncomeData, error)
	GetAuthorSubscribersStatistics(ctx context.Context, req dto.AuthorStatisticsRequest, groupBy string) ([]dto.SubscriberChange, map[uuid.UUID]*models.SubscriptionTier, int64, error)
	GetActiveSubscribers(ctx context.Context, authorID uuid.UUID, params dto.ActiveSubscribersParams, after *dto.ActiveSubscribersCursor, limit int) ([]dto.ActiveSubscriber, error)
	GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest, limit int) ([]dto.PostStatistics, error)
	GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest, limit int) ([]dto.PostStatistics, error)
	GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error)
}

var repoErrors = []struct{ from, to error }{
	{models.ErrDonationNotFound, ErrNotFound},
	{models.ErrAuthorNotFound, ErrNotFound},
	{models.ErrSelfDonation, ErrForbidden},
	{models.ErrIdempotencyKeyReused, ErrConflict},
	{models.ErrDonationValidation, ErrValidation},
	{models.ErrPaymentOrderNotFound, ErrNotFound},
	{models.ErrForbiddenUpdate, ErrForbidden},
	{models.ErrPaymentOrderValidation, ErrValidation},
	{models.ErrPaymentOperationConflict, ErrConflict},
	{models.ErrPaymentMethodNotFound, ErrNotFound},
	{models.ErrPaymentMethodValidation, ErrValidation},
	{models.ErrPaymentMethodConflict, ErrConflict},
	{models.ErrSubscriptionTierNameTaken, ErrConflict},
	{models.ErrSubscriptionTierPriceTaken, ErrConflict},
	{models.ErrSubscriptionTierPriceOutOfOrder, ErrConflict},
	{models.ErrSubscriptionTierArchived, ErrConflict},
	{models.ErrSubscriptionTierConflict, ErrConflict},
	{models.ErrSubscriptionTierUnavailable, ErrConflict},
	{models.ErrSubscriptionPriceChanged, ErrConflict},
	{models.ErrSubscriptionChanged, ErrConflict},
	{models.ErrSubscriptionPostAccessChanged, ErrConflict},
	{models.ErrSelfSubscription, ErrForbidden},
	{models.ErrSubscriptionPaymentFailed, ErrConflict},
	{models.ErrSubscriptionTierNotFound, ErrNotFound},
	{models.ErrSubscriptionTargetNotFound, ErrNotFound},
	{models.ErrSubscriptionTierValidation, ErrValidation},
}

func mapRepoError(op string, err error) error {
	for _, e := range repoErrors {
		if errors.Is(err, e.from) {
			return fmt.Errorf("%s: %w: %w", op, e.to, err)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

type MonetizationUsecase struct {
	payoutRepo      PayoutRepository
	payoutProvider  payoutprovider.Provider
	payoutConfig    payoutprovider.Config
	repo            MonetizationRepository
	paymentRepo     PaymentRepository
	paymentProvider paymentProvider.Provider
	identity        IdentityClient
	validator       *validator.Validator
}

func New(repo MonetizationRepository, paymentRepo PaymentRepository, provider paymentProvider.Provider, identity IdentityClient, v *validator.Validator) *MonetizationUsecase {
	return &MonetizationUsecase{
		repo:            repo,
		paymentRepo:     paymentRepo,
		paymentProvider: provider,
		identity:        identity,
		validator:       v,
	}
}
