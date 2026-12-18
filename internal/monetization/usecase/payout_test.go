package usecase_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	repoMock "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase/mock_monetization_usecase"
	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	gatewayMock "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider/mock_pkg_payout_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func payoutConfig() provider.Config {
	c := provider.DefaultConfig()
	c.GatewayID = "test-gateway"
	c.SecretKey = "test-gateway-secret"
	return c
}

func TestUsecase_PayoutSettingsDoNotExposeTokens(t *testing.T) {
	uc, _, _, _, identity := newUsecase(t)
	repo := repoMock.NewMockPayoutRepository(t)
	uc.ConfigurePayouts(repo, nil, payoutConfig())
	authorID, consent := uuid.New(), time.Now()
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().GetPayoutMethod(mock.Anything, authorID).
		Return(&models.PayoutMethod{
			Token:     ptr("private-card-token"),
			GatewayID: ptr("test-gateway"),
			Last4:     ptr("1234"),
			CardType:  ptr("Visa"),
			ConsentAt: &consent,
		}, nil).
		Once()
	settings, err := uc.GetPayoutSettings(context.Background(), authorID)
	require.NoError(t, err)
	require.True(t, settings.MethodReady)
	require.Equal(t, 300, settings.CommissionBPS)
	require.Equal(t, int64(5), settings.MinPaymentMinor)
	data, err := json.Marshal(settings)
	require.NoError(t, err)
	require.NotContains(t, string(data), "private-card-token")
	require.NotContains(t, string(data), "test-gateway-secret")
}

func TestUsecase_BindPayoutMethod(t *testing.T) {
	uc, _, _, _, identity := newUsecase(t)
	repo := repoMock.NewMockPayoutRepository(t)
	uc.ConfigurePayouts(repo, nil, payoutConfig())
	authorID := uuid.New()
	req := dto.BindPayoutMethodRequest{PayoutToken: "opaque.widget.token", Last4: "1234", CardType: "Visa", Consent: true}
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{authorID}).Return(activeIdentityAuthor(authorID), nil).Once()
	repo.EXPECT().BindPayoutMethod(mock.Anything, authorID, "test-gateway", req).Return(nil).Once()
	require.NoError(t, uc.BindPayoutMethod(context.Background(), authorID, req))
}

func TestUsecase_ProcessRequestedAuthorPayout(t *testing.T) {
	for _, tt := range []struct {
		name                                                                                                                         string
		existing, expired, pending, canceled, future, createError, getError, writeError, badMetadata, badAmount, nilResult, inactive bool
	}{
		{name: "requested payout is confirmed"},
		{name: "known ID only requires status GET", existing: true},
		{name: "pending does not count as completion", existing: true, pending: true},
		{name: "unknown status remains processing", existing: true, future: true},
		{name: "canceled is terminal", existing: true, canceled: true},
		{name: "creation timeout keeps the order", createError: true},
		{name: "POST success without GET is not completion", getError: true},
		{name: "expired idempotence only searches", expired: true},
		{name: "wrong metadata is rejected", existing: true, badMetadata: true},
		{name: "wrong amount is rejected", existing: true, badAmount: true},
		{name: "empty response is rejected", existing: true, nilResult: true},
		{name: "commit failure is retried", existing: true, writeError: true},
		{name: "inactive author is not paid", inactive: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, _, _, _, identity := newUsecase(t)
			repo := repoMock.NewMockPayoutRepository(t)
			gateway := gatewayMock.NewMockProvider(t)
			uc.ConfigurePayouts(repo, gateway, payoutConfig())
			started, completed := time.Now().Add(-time.Hour), time.Now().UTC()
			if tt.expired {
				started = time.Now().Add(-48 * time.Hour)
			}
			order := &models.PayoutOrder{
				ID:                  uuid.New(),
				AuthorID:            uuid.New(),
				GatewayID:           "test-gateway",
				Token:               ptr("opaque.card.token"),
				AmountMinor:         14550,
				Currency:            "RUB",
				Status:              models.PayoutProcessing,
				ProcessingStartedAt: &started,
			}
			if tt.inactive {
				order.ProcessingStartedAt = nil
			}
			if tt.existing {
				order.ProviderPayoutID = ptr("external-payout")
			}
			res := &provider.Result{
				OrderID:        order.ID,
				ExternalID:     "external-payout",
				AmountMinor:    14550,
				Currency:       "RUB",
				ProviderStatus: provider.StatusSucceeded,
				CompletedAt:    &completed,
			}
			if tt.pending {
				res.ProviderStatus = provider.StatusPending
				res.CompletedAt = nil
			}
			if tt.canceled {
				res.ProviderStatus = provider.StatusCanceled
				res.CompletedAt = nil
			}
			if tt.future {
				res.ProviderStatus = "future_status"
				res.CompletedAt = nil
			}
			if tt.badMetadata {
				res.OrderID = uuid.New()
			}
			if tt.badAmount {
				res.AmountMinor++
			}
			if tt.nilResult {
				res = nil
			}
			repo.EXPECT().ClaimPayoutOrders(mock.Anything, "test-gateway", 10).Return([]*models.PayoutOrder{order}, nil).Once()
			if tt.existing {
				gateway.EXPECT().GetPayoutStatus(mock.Anything, "external-payout").Return(res, nil).Once()
			} else if tt.expired {
				gateway.EXPECT().FindPayout(mock.Anything, order.ID, started, 10).Return(res, nil).Once()
			} else {
				users := activeIdentityAuthor(order.AuthorID)
				if tt.inactive {
					users = nil
				}
				if tt.inactive {
					identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{order.AuthorID}).Return(users, nil).Once()
					repo.EXPECT().CancelUnsentPayout(mock.Anything, order.ID).Return(nil).Once()
				}
				if !tt.inactive {
					gateway.EXPECT().CheckGateway(mock.Anything).Return(nil).Once()
					repo.EXPECT().StartPayout(mock.Anything, order.ID).Return(nil).Once()
					req := provider.Request{OrderID: order.ID, AmountMinor: 14550, Currency: "RUB", PayoutToken: "opaque.card.token"}
					if tt.createError {
						gateway.EXPECT().CreatePayout(mock.Anything, req).Return(nil, context.DeadlineExceeded).Once()
					} else {
						gateway.EXPECT().CreatePayout(mock.Anything, req).Return(res, nil).Once()
						repo.EXPECT().
							UpdatePayout(mock.Anything, mock.MatchedBy(func(u dto.PayoutUpdate) bool {
								return !u.Confirmed && u.OrderID == order.ID
							})).
							Return(nil).
							Once()
						if tt.getError {
							gateway.EXPECT().GetPayoutStatus(mock.Anything, "external-payout").Return(nil, context.DeadlineExceeded).Once()
						} else {
							gateway.EXPECT().GetPayoutStatus(mock.Anything, "external-payout").Return(res, nil).Once()
						}
					}
				}
			}
			wantErr := tt.createError || tt.getError || tt.writeError || tt.badMetadata || tt.badAmount || tt.nilResult
			if (!wantErr || tt.writeError) && !tt.inactive {
				var err error
				if tt.writeError {
					err = context.DeadlineExceeded
				}
				repo.EXPECT().
					UpdatePayout(mock.Anything, mock.MatchedBy(func(u dto.PayoutUpdate) bool {
						return u.Confirmed && u.OrderID == order.ID && u.AmountMinor == 14550
					})).
					Return(err).
					Once()
			}
			count, err := uc.ProcessAuthorPayouts(context.Background(), 10)
			if wantErr {
				require.Error(t, err)
				require.Zero(t, count)
			} else {
				require.NoError(t, err)
				if tt.pending || tt.future {
					require.Zero(t, count)
				} else {
					require.Equal(t, 1, count)
				}
			}
		})
	}
}

func TestUsecase_RequestedPayout(t *testing.T) {
	for _, tt := range []struct {
		name    string
		repoErr error
	}{
		{name: "reserves own balance"},
		{name: "insufficient funds", repoErr: dto.ErrInsufficientBalance},
		{name: "card required", repoErr: dto.ErrPayoutMethodRequired},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uc, _, _, _, identity := newUsecase(t)
			repo := repoMock.NewMockPayoutRepository(t)
			uc.ConfigurePayouts(repo, nil, payoutConfig())
			author := uuid.New()
			req := dto.CreatePayoutRequest{AmountMinor: 1234, RequestKey: uuid.New()}
			identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{author}).Return(activeIdentityAuthor(author), nil).Once()
			var order *models.PayoutOrder
			if tt.repoErr == nil {
				order = &models.PayoutOrder{
					ID:          uuid.New(),
					AuthorID:    author,
					AmountMinor: 1234,
					Currency:    "RUB",
					Status:      "pending",
					Token:       ptr("private-token"),
				}
			}
			repo.EXPECT().CreatePayoutOrder(mock.Anything, author, "test-gateway", req).Return(order, tt.repoErr).Once()
			result, err := uc.CreateAuthorPayout(context.Background(), author, req)
			if tt.repoErr != nil {
				require.ErrorIs(t, err, tt.repoErr)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.Equal(t, order.ID, result.ID)
				data, err := json.Marshal(result)
				require.NoError(t, err)
				require.NotContains(t, string(data), "private-token")
			}
		})
	}
}

func TestUsecase_AuthorBalance(t *testing.T) {
	uc, _, _, _, identity := newUsecase(t)
	repo := repoMock.NewMockPayoutRepository(t)
	uc.ConfigurePayouts(repo, nil, provider.DefaultConfig())
	author := uuid.New()
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{author}).Return(activeIdentityAuthor(author), nil).Once()
	repo.EXPECT().GetAuthorBalance(mock.Anything, author).
		Return(&dto.AuthorBalance{AvailableMinor: 970, Currency: "RUB"}, nil).
		Once()
	result, err := uc.GetAuthorBalance(context.Background(), author)
	require.NoError(t, err)
	require.Equal(t, int64(970), result.AvailableMinor)

}
