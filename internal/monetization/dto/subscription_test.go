package dto_test

import (
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCreateSubscriptionTierRequest_ValidatesContractFields(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	valid := dto.CreateSubscriptionTierRequest{Name: "Bronze", PriceMinor: 100}

	require.NoError(t, valid.Validate(v))
	valid.PriceMinor = 99999900
	require.NoError(t, valid.Validate(v))

	tests := []struct {
		name string
		req  dto.CreateSubscriptionTierRequest
		err  error
	}{
		{name: "name", req: dto.CreateSubscriptionTierRequest{Description: "", PriceMinor: 100}, err: dto.ErrInvalidTierName},
		{name: "description", req: dto.CreateSubscriptionTierRequest{Name: "Bronze", Description: strings.Repeat("x", 1001), PriceMinor: 100}, err: dto.ErrInvalidTierDescription},
		{name: "price below contract minimum", req: dto.CreateSubscriptionTierRequest{Name: "Bronze", PriceMinor: 0}, err: dto.ErrInvalidTierPrice},
		{name: "price not in whole rubles", req: dto.CreateSubscriptionTierRequest{Name: "Bronze", PriceMinor: 101}, err: dto.ErrInvalidTierPrice},
		{name: "price above contract maximum", req: dto.CreateSubscriptionTierRequest{Name: "Bronze", PriceMinor: 100000000}, err: dto.ErrInvalidTierPrice},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.req.Validate(v)
			require.ErrorIs(t, err, validator.ErrValidation)
			require.ErrorIs(t, err, tt.err)
		})
	}
}

func TestUpdateSubscriptionTierRequest_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	valid := dto.UpdateSubscriptionTierRequest{
		Name: "Bronze", Description: "Entry tier", PriceMinor: 100, Status: dto.TierStatusOpen,
	}
	require.NoError(t, valid.Validate(v))
	require.NoError(t, (dto.UpdateSubscriptionTierRequest{Status: dto.TierStatusArchived}).Validate(v))

	tests := []struct {
		name string
		req  dto.UpdateSubscriptionTierRequest
	}{
		{name: "unknown status", req: dto.UpdateSubscriptionTierRequest{Status: "hidden"}},
		{name: "invalid open tier fields", req: dto.UpdateSubscriptionTierRequest{Status: dto.TierStatusOpen}},
		{
			name: "invalid open tier price",
			req: dto.UpdateSubscriptionTierRequest{
				Name: "Bronze", Description: "Entry tier", PriceMinor: 101, Status: dto.TierStatusOpen,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, tt.req.Validate(v), validator.ErrValidation)
		})
	}
}

func TestCreateSubscriptionRequest_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	tierID := uuid.New()
	subscriptionID := uuid.New()
	currentTierID := uuid.New()
	validSubscribe := dto.CreateSubscriptionRequest{
		Action: "subscribe", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
	}
	require.NoError(t, validSubscribe.Validate(v))

	validUpgrade := dto.CreateSubscriptionRequest{
		Action: "upgrade", TierID: tierID,
		ExpectedSubscriptionID: &subscriptionID, ExpectedCurrentTierID: &currentTierID,
		ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
	}
	require.NoError(t, validUpgrade.Validate(v))

	nilID := uuid.Nil
	tests := []struct {
		name string
		req  dto.CreateSubscriptionRequest
	}{
		{name: "invalid action", req: dto.CreateSubscriptionRequest{
			Action: "cancel", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
		}},
		{name: "missing tier", req: dto.CreateSubscriptionRequest{
			Action: "subscribe", ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
		}},
		{name: "invalid expected price", req: dto.CreateSubscriptionRequest{
			Action: "subscribe", TierID: tierID, ExpectedPriceMinor: 101, RequestKey: uuid.NewString(),
		}},
		{name: "invalid request key", req: dto.CreateSubscriptionRequest{
			Action: "subscribe", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: "not-a-uuid",
		}},
		{name: "subscribe with expected IDs", req: dto.CreateSubscriptionRequest{
			Action: "subscribe", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
			ExpectedSubscriptionID: &subscriptionID, ExpectedCurrentTierID: &currentTierID,
		}},
		{name: "upgrade without expected IDs", req: dto.CreateSubscriptionRequest{
			Action: "upgrade", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
		}},
		{name: "upgrade with nil expected IDs", req: dto.CreateSubscriptionRequest{
			Action: "upgrade", TierID: tierID, ExpectedPriceMinor: 100, RequestKey: uuid.NewString(),
			ExpectedSubscriptionID: &nilID, ExpectedCurrentTierID: &nilID,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, tt.req.Validate(v), validator.ErrValidation)
		})
	}
}

func TestSubscriptionTierRequest_Normalize(t *testing.T) {
	t.Parallel()

	create := dto.CreateSubscriptionTierRequest{
		Name: "  Bronze  ", Description: "  Entry tier\n", PriceMinor: 100,
	}.Normalize()
	require.Equal(t, dto.CreateSubscriptionTierRequest{
		Name: "Bronze", Description: "Entry tier", PriceMinor: 100,
	}, create)

	update := dto.UpdateSubscriptionTierRequest{
		Name: "  Bronze  ", Description: "  Entry tier\n", PriceMinor: 100, Status: dto.TierStatusOpen,
	}.Normalize()
	require.Equal(t, dto.UpdateSubscriptionTierRequest{
		Name: "Bronze", Description: "Entry tier", PriceMinor: 100, Status: dto.TierStatusOpen,
	}, update)
}
