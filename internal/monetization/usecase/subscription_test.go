package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	usecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestMonetizationUsecase_GetMySubscriptionTiers(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierIDs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	archivedAt := time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	cursor := &dto.SubscriptionTierCursor{PriceMinor: 1200, TierID: tierIDs[0]}
	tiers := []*models.SubscriptionTier{
		{ID: tierIDs[0], Name: "Bronze", Description: "Bronze tier", PriceMinor: 1200, Currency: "RUB"},
		{ID: tierIDs[1], Name: "Silver", Description: "Silver tier", PriceMinor: 2400, Currency: "RUB", ArchivedAt: &archivedAt},
		{ID: tierIDs[2], Name: "Gold", Description: "Gold tier", PriceMinor: 3600, Currency: "RUB"},
	}

	uc, repo, _, _, _ := newUsecase(t)
	repo.On("GetSubscriptionTiers", mock.Anything, authorID, cursor, pageLimit+1).
		Return(tiers, nil).Once()

	got, err := uc.GetMySubscriptionTiers(context.Background(), authorID, cursor, pageLimit)

	require.NoError(t, err)
	require.Equal(t, &dto.SubscriptionTierPage{
		Items: []*dto.SubscriptionTier{
			{ID: tierIDs[0], Name: "Bronze", Description: "Bronze tier", PriceMinor: 1200, Currency: "RUB", Status: "open"},
			{ID: tierIDs[1], Name: "Silver", Description: "Silver tier", PriceMinor: 2400, Currency: "RUB", Status: "archived"},
		},
		Next: &dto.SubscriptionTierCursor{PriceMinor: 2400, TierID: tierIDs[1]},
	}, got)
}

func TestMonetizationUsecase_GetMySubscriptionTiers_RepositoryError(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	uc, repo, _, _, _ := newUsecase(t)
	repo.On("GetSubscriptionTiers", mock.Anything, authorID, (*dto.SubscriptionTierCursor)(nil), pageLimit+1).
		Return(nil, technicalErr).Once()

	got, err := uc.GetMySubscriptionTiers(context.Background(), authorID, nil, pageLimit)

	require.Nil(t, got)
	require.ErrorIs(t, err, technicalErr)
}

func TestMonetizationUsecase_GetSubscriptionOptions_InactiveAuthorNotFound(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	uc, _, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(map[uuid.UUID]*identitycontracts.UserInfo{
			authorID: {ID: authorID, Status: "deleted"},
		}, nil).Once()

	got, err := uc.GetSubscriptionOptions(context.Background(), uuid.Nil, authorID, nil, nil, pageLimit)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrNotFound)
}

func TestMonetizationUsecase_UpdateSubscriptionTier(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierID := uuid.New()
	archivedAt := time.Now()
	req := dto.UpdateSubscriptionTierRequest{
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
		Status:      "archived",
	}
	tier := &models.SubscriptionTier{
		ID:          tierID,
		AuthorID:    authorID,
		Name:        req.Name,
		Description: req.Description,
		PriceMinor:  req.PriceMinor,
		Currency:    "RUB",
		ArchivedAt:  &archivedAt,
	}

	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Twice()
	repo.On("UpdateSubscriptionTier", mock.Anything, authorID, tierID, req).
		Return(tier, nil).Once()

	got, err := uc.UpdateSubscriptionTier(context.Background(), authorID, tierID, req)

	require.NoError(t, err)
	require.Equal(t, &dto.SubscriptionTier{
		ID:          tierID,
		Name:        req.Name,
		Description: req.Description,
		PriceMinor:  req.PriceMinor,
		Currency:    "RUB",
		Status:      "archived",
	}, got)
}

func TestMonetizationUsecase_UpdateSubscriptionTier_Validation(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierID := uuid.New()
	req := dto.UpdateSubscriptionTierRequest{
		Name:        "x",
		Description: "Bronze tier",
		PriceMinor:  50000,
		Status:      "invalid",
	}
	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.On("UpdateSubscriptionTier", mock.Anything, authorID, tierID, req).
		Return(nil, models.ErrSubscriptionTierValidation).Once()

	got, err := uc.UpdateSubscriptionTier(context.Background(), authorID, tierID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrValidation)
}

func TestMonetizationUsecase_UpdateSubscriptionTier_Conflict(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierID := uuid.New()
	req := dto.UpdateSubscriptionTierRequest{
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
		Status:      "open",
	}
	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.On("UpdateSubscriptionTier", mock.Anything, authorID, tierID, req).
		Return(nil, models.ErrSubscriptionTierConflict).Once()

	got, err := uc.UpdateSubscriptionTier(context.Background(), authorID, tierID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrConflict)
	require.ErrorIs(t, err, models.ErrSubscriptionTierConflict)
}

func TestMonetizationUsecase_CreateSubscriptionTier(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierID := uuid.New()
	createdAt := time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	req := dto.CreateSubscriptionTierRequest{
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
	}
	tier := &models.SubscriptionTier{
		ID:          tierID,
		AuthorID:    authorID,
		Name:        req.Name,
		Description: req.Description,
		PriceMinor:  req.PriceMinor,
		Currency:    "RUB",
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}

	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Twice()
	repo.On("CreateSubscriptionTier", mock.Anything, authorID, req).
		Return(tier, nil).Once()

	got, err := uc.CreateSubscriptionTier(context.Background(), authorID, req)

	require.NoError(t, err)
	require.Equal(t, &dto.SubscriptionTier{
		ID:          tierID,
		Name:        req.Name,
		Description: req.Description,
		PriceMinor:  req.PriceMinor,
		Currency:    "RUB",
		Status:      "open",
	}, got)
}

func TestMonetizationUsecase_CreateSubscriptionTier_Validation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		author uuid.UUID
		req    dto.CreateSubscriptionTierRequest
	}{
		{
			name:   "invalid request",
			author: uuid.New(),
			req:    dto.CreateSubscriptionTierRequest{Name: "Bronze", Description: "Bronze tier"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			uc, repo, _, _, identity := newUsecase(t)
			if tt.author != uuid.Nil {
				identity.On("GetUsers", mock.Anything, []uuid.UUID{tt.author}).
					Return(activeIdentityAuthor(tt.author), nil).Once()
				repo.On("CreateSubscriptionTier", mock.Anything, tt.author, tt.req).
					Return(nil, models.ErrSubscriptionTierValidation).Once()
			}
			got, err := uc.CreateSubscriptionTier(context.Background(), tt.author, tt.req)

			require.Nil(t, got)
			require.ErrorIs(t, err, usecase.ErrValidation)
		})
	}
}

func TestMonetizationUsecase_CreateSubscriptionTier_RepositoryErrors(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	req := dto.CreateSubscriptionTierRequest{Name: "Bronze", Description: "Bronze tier", PriceMinor: 50000}
	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.On("CreateSubscriptionTier", mock.Anything, authorID, req).
		Return(nil, models.ErrSubscriptionTierConflict).Once()

	got, err := uc.CreateSubscriptionTier(context.Background(), authorID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrConflict)
	require.ErrorIs(t, err, models.ErrSubscriptionTierConflict)
}

func TestMonetizationUsecase_CreateSubscriptionTier_RepositoryFailure(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	req := dto.CreateSubscriptionTierRequest{Name: "Bronze", Description: "Bronze tier", PriceMinor: 50000}
	repoErr := errors.New("storage unavailable")
	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.On("CreateSubscriptionTier", mock.Anything, authorID, req).
		Return(nil, repoErr).Once()

	got, err := uc.CreateSubscriptionTier(context.Background(), authorID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, repoErr)
}

func TestMonetizationUsecase_CreateSubscriptionTier_RechecksAuthorStatus(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	tierID := uuid.New()
	req := dto.CreateSubscriptionTierRequest{
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
	}
	tier := &models.SubscriptionTier{ID: tierID}
	uc, repo, _, _, identity := newUsecase(t)
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.On("CreateSubscriptionTier", mock.Anything, authorID, req).
		Return(tier, nil).Once()
	identity.On("GetUsers", mock.Anything, []uuid.UUID{authorID}).
		Return(inactiveIdentityAuthor(authorID), nil).Once()

	got, err := uc.CreateSubscriptionTier(context.Background(), authorID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrNotFound)
}

func activeIdentityAuthor(authorID uuid.UUID) map[uuid.UUID]*identitycontracts.UserInfo {
	return map[uuid.UUID]*identitycontracts.UserInfo{
		authorID: {ID: authorID, Status: "active"},
	}
}

func inactiveIdentityAuthor(authorID uuid.UUID) map[uuid.UUID]*identitycontracts.UserInfo {
	return map[uuid.UUID]*identitycontracts.UserInfo{
		authorID: {ID: authorID, Status: "deleted"},
	}
}

func TestMonetizationUsecase_GetSubscriptionOptions(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	authorID := uuid.New()
	postID := uuid.New()
	tierIDs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	cursor := &dto.SubscriptionTierCursor{PriceMinor: 50000, TierID: tierIDs[0]}
	periodEndsAt := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)

	uc, repo, _, _, identity := newUsecase(t)
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Twice()
	repo.EXPECT().GetSubscriptionOptions(
		mock.Anything, readerID, authorID, &postID, cursor, pageLimit+1,
	).Return([]*models.SubscriptionTier{
		{ID: tierIDs[0], Name: "Bronze", PriceMinor: 50000, Currency: "RUB"},
		{ID: tierIDs[1], Name: "Silver", PriceMinor: 100000, Currency: "RUB"},
		{ID: tierIDs[2], Name: "Gold", PriceMinor: 150000, Currency: "RUB"},
	}, &models.CurrentSubscription{
		ID:           uuid.New(),
		TierID:       tierIDs[0],
		TierName:     "Bronze",
		TierStatus:   dto.TierStatusOpen,
		PriceMinor:   50000,
		Currency:     "RUB",
		PeriodEndsAt: periodEndsAt,
	}, nil).Once()

	got, err := uc.GetSubscriptionOptions(context.Background(), readerID, authorID, &postID, cursor, pageLimit)

	require.NoError(t, err)
	require.Len(t, got.Items, pageLimit)
	require.Equal(t, &dto.SubscriptionTier{
		ID: tierIDs[0], Name: "Bronze", PriceMinor: 50000, Currency: "RUB",
	}, got.Items[0])
	require.Equal(t, &dto.SubscriptionTier{
		ID: tierIDs[1], Name: "Silver", PriceMinor: 100000, Currency: "RUB",
	}, got.Items[1])
	require.Equal(t, &dto.SubscriptionTierCursor{PriceMinor: 100000, TierID: tierIDs[1]}, got.Next)
	require.Equal(t, &dto.CurrentSubscription{
		ID: got.CurrentSubscription.ID,
		Tier: dto.SubscriptionTierReference{
			ID: tierIDs[0], Name: "Bronze", Status: dto.TierStatusOpen,
		},
		PriceMinor: 50000, Currency: "RUB", PeriodEndsAt: periodEndsAt,
	}, got.CurrentSubscription)
}

func TestMonetizationUsecase_GetSubscriptionOptions_RepositoryError(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	authorID := uuid.New()
	uc, repo, _, _, identity := newUsecase(t)
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().GetSubscriptionOptions(
		mock.Anything, readerID, authorID, (*uuid.UUID)(nil), (*dto.SubscriptionTierCursor)(nil), pageLimit+1,
	).Return(nil, nil, technicalErr).Once()

	got, err := uc.GetSubscriptionOptions(context.Background(), readerID, authorID, nil, nil, pageLimit)

	require.Nil(t, got)
	require.ErrorIs(t, err, technicalErr)
}

func TestMonetizationUsecase_CreateSubscription(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	subscription := &models.CurrentSubscription{
		ID: uuid.New(), TierID: tierID, TierName: "Bronze", TierStatus: dto.TierStatusOpen,
		PriceMinor: amountMinor, Currency: currency, PeriodEndsAt: donationTime.Add(30 * 24 * time.Hour),
	}
	req := dto.CreateSubscriptionRequest{
		AuthorID:           authorID,
		Action:             "subscribe",
		TierID:             tierID,
		ExpectedPriceMinor: amountMinor,
		RequestKey:         uuid.NewString(),
		Provider:           models.PaymentProviderMock,
		SavePaymentMethod:  true,
	}

	uc, repo, payments, provider, identity := newUsecase(t)
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Twice()
	repo.EXPECT().CreateSubscriptionWithPayment(mock.Anything, mock.MatchedBy(func(got dto.CreateSubscriptionWithPayment) bool {
		return got.PaymentMethodID == nil && got.ReaderID == readerID &&
			got.AuthorID == authorID &&
			got.Action == req.Action &&
			got.TierID == tierID &&
			got.ExpectedPriceMinor == amountMinor &&
			got.RequestKey == req.RequestKey &&
			got.ExpiresAt != nil &&
			got.ExpiresAt.After(time.Now()) &&
			got.ExpiresAt.Before(time.Now().Add(16*time.Minute))
	})).Return(&models.CurrentSubscription{ID: subscription.ID}, order(models.StatusPending), nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).
		Return(order(models.StatusPending), nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	payments.EXPECT().StartPayment(mock.Anything, orderID).
		Return(func() *models.PaymentOrder { o := order(models.StatusProcessing); o.SavePaymentMethod = true; return o }(), true, nil).Once()
	provider.EXPECT().Charge(mock.Anything, chargeRequest(true)).Return(&paymentprovider.ChargeResult{
		Status: paymentprovider.ChargeSucceeded, ExternalID: "subscription-payment",
		AmountMinor: amountMinor, Currency: currency, CompletedAt: donationTime,
	}, nil).Once()
	payments.EXPECT().CompleteSuccessfulPayment(mock.Anything, mock.MatchedBy(func(payment dto.PaymentToComplete) bool {
		return payment.OrderID == orderID &&
			payment.ProviderPaymentID == "subscription-payment" &&
			payment.ChargedAmountMinor == amountMinor && payment.ChargedCurrency == currency
	})).Return(false, nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(models.StatusPaid), nil).Once()
	repo.EXPECT().ActivateSubscription(mock.Anything, orderID).Return(subscription, nil).Once()

	got, err := uc.CreateSubscription(context.Background(), readerID, req)

	require.NoError(t, err)
	require.Equal(t, &dto.CurrentSubscription{
		ID: subscription.ID,
		Tier: dto.SubscriptionTierReference{
			ID: tierID, Name: "Bronze", Status: dto.TierStatusOpen,
		},
		PriceMinor: amountMinor, Currency: currency, PeriodEndsAt: subscription.PeriodEndsAt,
	}, got.CurrentSubscription)
}

func TestMonetizationUsecase_CreateSubscriptionRejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		readerID      uuid.UUID
		req           dto.CreateSubscriptionRequest
		self          bool
		checkProvider bool
		wantErr       error
	}{
		{
			name:     "self subscription",
			readerID: uuid.New(),
			req: dto.CreateSubscriptionRequest{
				Action: "subscribe", TierID: uuid.New(), ExpectedPriceMinor: 50000, RequestKey: uuid.NewString(),
			},
			self:    true,
			wantErr: usecase.ErrForbidden,
		},
		{
			name:     "unsupported provider",
			readerID: uuid.New(),
			req: dto.CreateSubscriptionRequest{
				AuthorID: uuid.New(), Provider: "unsupported",
			},
			checkProvider: true,
			wantErr:       usecase.ErrValidation,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.self {
				tt.req.AuthorID = tt.readerID
			}
			uc, _, _, provider, _ := newUsecase(t)
			if tt.checkProvider {
				provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			}

			got, err := uc.CreateSubscription(context.Background(), tt.readerID, tt.req)

			require.Nil(t, got)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestMonetizationUsecase_CreateSubscriptionPaymentFailure(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	req := dto.CreateSubscriptionRequest{
		AuthorID: authorID, Action: "subscribe", TierID: tierID,
		ExpectedPriceMinor: amountMinor, RequestKey: uuid.NewString(), Provider: models.PaymentProviderMock,
	}
	uc, repo, payments, provider, identity := newUsecase(t)
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().CreateSubscriptionWithPayment(mock.Anything, mock.Anything).
		Return(&models.CurrentSubscription{ID: uuid.New()}, order(models.StatusFailed), nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).
		Return(order(models.StatusFailed), nil).Once()
	repo.EXPECT().FailSubscriptionPurchase(mock.Anything, orderID).Return(nil).Once()

	got, err := uc.CreateSubscription(context.Background(), readerID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrConflict)
	require.ErrorIs(t, err, models.ErrSubscriptionPaymentFailed)
}

func TestMonetizationUsecase_CreateSubscriptionCompensatesActivationFailure(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	subscriptionID := uuid.New()
	req := dto.CreateSubscriptionRequest{
		AuthorID: authorID, Action: "subscribe", TierID: tierID,
		ExpectedPriceMinor: amountMinor, RequestKey: uuid.NewString(), Provider: models.PaymentProviderMock,
	}
	uc, repo, payments, provider, identity := newUsecase(t)
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).
		Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().CreateSubscriptionWithPayment(mock.Anything, mock.Anything).
		Return(&models.CurrentSubscription{ID: subscriptionID}, order(models.StatusPending), nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).
		Return(order(models.StatusPending), nil).Once()
	payments.EXPECT().StartPayment(mock.Anything, orderID).
		Return(order(models.StatusProcessing), true, nil).Once()
	provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(&paymentprovider.ChargeResult{
		Status: paymentprovider.ChargeSucceeded, ExternalID: "subscription-payment",
		AmountMinor: amountMinor, Currency: currency, CompletedAt: donationTime,
	}, nil).Once()
	payments.EXPECT().CompleteSuccessfulPayment(mock.Anything, mock.Anything).Return(false, nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(models.StatusPaid), nil).Once()
	activateErr := models.ErrSubscriptionTargetNotFound
	repo.EXPECT().ActivateSubscription(mock.Anything, orderID).Return(nil, activateErr).Once()
	repo.EXPECT().CancelSubscription(mock.Anything, subscriptionID).Return(nil).Once()
	payments.EXPECT().RefundPaidOrder(mock.Anything, orderID, "subscription_activation_failed").Return(nil).Once()

	got, err := uc.CreateSubscription(context.Background(), readerID, req)

	require.Nil(t, got)
	require.ErrorIs(t, err, usecase.ErrNotFound)
	require.ErrorIs(t, err, activateErr)
}

func TestMonetizationUsecase_CheckAccess(t *testing.T) {
	t.Parallel()

	viewerID := uuid.New()
	authorID := uuid.New()
	otherAuthorID := uuid.New()
	postIDs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	tierIDs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	currentTierID := uuid.New()
	currentPrice := int64(25000)
	lowestPrice := int64(70000)
	queries := []dto.AccessQuery{
		{PostID: postIDs[0], AuthorID: authorID, RequiredTierID: tierIDs[0]},
		{PostID: postIDs[1], AuthorID: otherAuthorID, RequiredTierID: tierIDs[1]},
		{PostID: postIDs[2], AuthorID: authorID, RequiredTierID: tierIDs[2]},
		{PostID: postIDs[3], AuthorID: viewerID, RequiredTierID: tierIDs[3]},
	}
	uc, repo, _, _, _ := newUsecase(t)
	repo.EXPECT().GetSubscriptionTiersByIDs(mock.Anything, []uuid.UUID{tierIDs[0], tierIDs[1], tierIDs[2], tierIDs[3]}).
		Return(map[uuid.UUID]*models.SubscriptionTier{
			tierIDs[0]: {ID: tierIDs[0], AuthorID: authorID, Name: "Gold", PriceMinor: 50000},
			tierIDs[1]: {ID: tierIDs[1], AuthorID: otherAuthorID, Name: "Silver", PriceMinor: 20000},
			tierIDs[2]: {ID: tierIDs[2], AuthorID: otherAuthorID, Name: "Wrong owner", PriceMinor: 30000},
			tierIDs[3]: {ID: tierIDs[3], AuthorID: viewerID, Name: "Self", PriceMinor: 10000},
		}, nil).Once()
	repo.EXPECT().GetActiveSubscriptions(mock.Anything, viewerID, mock.Anything).
		Return(map[uuid.UUID]*models.CurrentSubscription{
			authorID: {
				TierID: currentTierID, TierName: "Bronze", PriceMinor: currentPrice,
			},
			otherAuthorID: {PriceMinor: 30000},
		}, nil).Once()
	repo.EXPECT().GetLowestOpenTierPrice(mock.Anything, authorID, int64(50000), &currentPrice).
		Return(&lowestPrice, nil).Once()

	got, err := uc.CheckAccess(context.Background(), &viewerID, queries, true)

	require.NoError(t, err)
	require.Equal(t, []dto.AccessDecision{
		{
			PostID: postIDs[0],
			Restriction: &dto.AccessRestriction{
				Reason: dto.ReasonUpgradeRequired,
				RequiredTier: dto.SubscriptionTierReference{
					ID: tierIDs[0], Name: "Gold", Status: dto.TierStatusOpen,
				},
				CurrentTier:               &dto.SubscriptionTierReference{ID: currentTierID, Name: "Bronze"},
				LowestAvailablePriceMinor: &lowestPrice,
				Currency:                  "RUB",
			},
		},
		{PostID: postIDs[1], Allowed: true},
		{PostID: postIDs[2]},
		{PostID: postIDs[3], Allowed: true},
	}, got)
}

func TestMonetizationUsecase_CheckAccessWithoutViewerDoesNotBuildRestriction(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	postID := uuid.New()
	tierID := uuid.New()
	query := dto.AccessQuery{PostID: postID, AuthorID: authorID, RequiredTierID: tierID}
	uc, repo, _, _, _ := newUsecase(t)
	repo.EXPECT().GetSubscriptionTiersByIDs(mock.Anything, []uuid.UUID{tierID}).
		Return(map[uuid.UUID]*models.SubscriptionTier{
			tierID: {ID: tierID, AuthorID: authorID, Name: "Bronze", PriceMinor: 50000},
		}, nil).Once()

	got, err := uc.CheckAccess(context.Background(), nil, []dto.AccessQuery{query}, false)

	require.NoError(t, err)
	require.Equal(t, []dto.AccessDecision{{PostID: postID}}, got)
}

func TestMonetizationUsecase_ListAccessibleTiers(t *testing.T) {
	t.Parallel()

	readerID := uuid.New()
	tierIDs := []uuid.UUID{uuid.New(), uuid.New()}
	uc, repo, _, _, _ := newUsecase(t)

	empty, err := uc.ListAccessibleTiers(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, empty)

	repo.EXPECT().ListAccessibleTiers(mock.Anything, readerID).Return(tierIDs, nil).Once()
	got, err := uc.ListAccessibleTiers(context.Background(), &readerID)

	require.NoError(t, err)
	require.Equal(t, tierIDs, got)
}

func TestMonetizationUsecase_ValidateTiers(t *testing.T) {
	t.Parallel()

	authorID := uuid.New()
	otherAuthorID := uuid.New()
	tierIDs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	archivedAt := time.Now()
	uc, repo, _, _, _ := newUsecase(t)
	repo.EXPECT().GetSubscriptionTiersByIDs(mock.Anything, tierIDs).
		Return(map[uuid.UUID]*models.SubscriptionTier{
			tierIDs[0]: {ID: tierIDs[0], AuthorID: authorID},
			tierIDs[1]: {ID: tierIDs[1], AuthorID: authorID, ArchivedAt: &archivedAt},
			tierIDs[2]: {ID: tierIDs[2], AuthorID: otherAuthorID},
		}, nil).Once()

	got, err := uc.ValidateTiers(context.Background(), authorID, tierIDs)

	require.NoError(t, err)
	require.Equal(t, []dto.TierValidation{
		{TierID: tierIDs[0], BelongsToAuthor: true, Status: dto.TierStatusOpen},
		{TierID: tierIDs[1], BelongsToAuthor: true, Status: dto.TierStatusArchived},
		{TierID: tierIDs[2]},
	}, got)
}

func TestMonetizationUsecase_CreateSubscription_Redirect(t *testing.T) {
	readerID, authorID, tierID := uuid.New(), uuid.New(), uuid.New()
	req := dto.CreateSubscriptionRequest{
		AuthorID: authorID, Action: "subscribe", TierID: tierID, ExpectedPriceMinor: amountMinor,
		RequestKey: uuid.NewString(), Provider: models.PaymentProviderMock,
	}
	uc, repo, payments, provider, identity := newUsecase(t)
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().CreateSubscriptionWithPayment(mock.Anything, mock.Anything).
		Return(&models.CurrentSubscription{ID: uuid.New()}, order(models.StatusPending), nil).Once()
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(models.StatusPending), nil).Once()
	provider.EXPECT().Name().Return(models.PaymentProviderMock).Twice()
	payments.EXPECT().StartPayment(mock.Anything, orderID).Return(order(models.StatusProcessing), true, nil).Once()
	externalID, link := "subscription-redirect", "https://example.test/confirm"
	provider.EXPECT().Charge(mock.Anything, chargeRequest(false)).Return(&paymentprovider.ChargeResult{
		Status: paymentprovider.ChargePending, ProviderStatus: "pending", ExternalID: externalID, ConfirmationURL: link,
	}, nil).Once()
	payments.EXPECT().RecordPendingPayment(mock.Anything, orderID, externalID, "pending", &link).Return(nil).Once()
	final := order(models.StatusProcessing)
	final.ProviderPaymentID, final.ConfirmationURL = &externalID, &link
	payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(final, nil).Once()
	result, err := uc.CreateSubscription(context.Background(), readerID, req)
	require.NoError(t, err)
	require.Equal(t, orderID, result.PaymentOrderID)
	require.Equal(t, "processing", result.Status)
	require.Equal(t, &link, result.ConfirmationURL)
	require.Nil(t, result.CurrentSubscription)
}

func TestMonetizationUsecase_RenewSubscriptions(t *testing.T) {
	for _, tt := range []struct {
		name              string
		status            models.PaymentOrderStatus
		paid              bool
		activationFailure bool
		inactiveAuthor    bool
	}{
		{name: "successful period activates subscription", status: models.StatusPaid},
		{name: "paid renewal recovers after restart", paid: true},
		{name: "pending payment leaves subscription unchanged", status: models.StatusPending},
		{name: "failed payment uses existing failure handling", status: models.StatusFailed},
		{name: "canceled payment uses existing failure handling", status: models.StatusCanceled},
		{name: "activation failure compensates payment", paid: true, activationFailure: true},
		{name: "inactive author is not charged", status: models.StatusPending, inactiveAuthor: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, repo, payments, provider, identity := newUsecase(t)
			subscriptionID, authorID := uuid.New(), uuid.New()
			provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
			repo.EXPECT().CreateSubscriptionRenewalOrders(mock.Anything, models.PaymentProviderMock, 10).Return([]dto.SubscriptionRenewal{{OrderID: orderID, SubscriptionID: subscriptionID, AuthorID: authorID, Paid: tt.paid}}, nil).Once()
			if !tt.paid {
				if tt.inactiveAuthor {
					identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(nil, nil).Once()
				} else {
					identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
					payments.EXPECT().GetOrderByID(mock.Anything, orderID).Return(order(tt.status), nil).Once()
					if tt.status == models.StatusPending {
						provider.EXPECT().Name().Return(models.PaymentProviderMock).Once()
						payments.EXPECT().StartPayment(mock.Anything, orderID).Return(order(models.StatusPending), false, nil).Once()
					}
				}
			}
			if tt.paid || tt.status == models.StatusPaid {
				if tt.activationFailure {
					repo.EXPECT().ActivateSubscription(mock.Anything, orderID).Return(nil, models.ErrSubscriptionChanged).Once()
					repo.EXPECT().CancelSubscription(mock.Anything, subscriptionID).Return(nil).Once()
					payments.EXPECT().RefundPaidOrder(mock.Anything, orderID, "subscription_activation_failed").Return(nil).Once()
				} else {
					repo.EXPECT().ActivateSubscription(mock.Anything, orderID).Return(&models.CurrentSubscription{ID: subscriptionID}, nil).Once()
					identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
				}
			} else if tt.status == models.StatusFailed || tt.status == models.StatusCanceled {
				repo.EXPECT().FailSubscriptionPurchase(mock.Anything, orderID).Return(nil).Once()
			}
			count, err := uc.RenewSubscriptions(context.Background(), 10)
			if tt.activationFailure || tt.inactiveAuthor {
				require.Error(t, err)
				require.Zero(t, count)
			} else {
				require.NoError(t, err)
				if tt.paid || tt.status == models.StatusPaid {
					require.Equal(t, 1, count)
				} else {
					require.Zero(t, count)
				}
			}
		})
	}
}
