package dto_test

import (
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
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
