package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/stretchr/testify/require"
)

func TestHandleError_MapsSubscriptionErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
	}{
		{name: "invalid tier name", err: errors.Join(validator.ErrValidation, dto.ErrInvalidTierName), wantStatus: http.StatusBadRequest, wantError: "invalid_name"},
		{name: "duplicate tier name", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionTierNameTaken), wantStatus: http.StatusBadRequest, wantError: "invalid_name"},
		{name: "invalid tier description", err: errors.Join(validator.ErrValidation, dto.ErrInvalidTierDescription), wantStatus: http.StatusBadRequest, wantError: "invalid_description"},
		{name: "invalid tier price", err: errors.Join(validator.ErrValidation, dto.ErrInvalidTierPrice), wantStatus: http.StatusBadRequest, wantError: "invalid_price"},
		{name: "tier price taken", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionTierConflict, models.ErrSubscriptionTierPriceTaken), wantStatus: http.StatusConflict, wantError: "tier_price_taken"},
		{name: "tier price out of order", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionTierConflict, models.ErrSubscriptionTierPriceOutOfOrder), wantStatus: http.StatusConflict, wantError: "tier_price_out_of_order"},
		{name: "archived tier", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionTierArchived), wantStatus: http.StatusConflict, wantError: "tier_archived"},
		{name: "tier not found", err: errors.Join(usecase.ErrNotFound, models.ErrSubscriptionTierNotFound), wantStatus: http.StatusNotFound, wantError: "tier_not_found"},
		{name: "subscription target not found", err: errors.Join(usecase.ErrNotFound, models.ErrSubscriptionTargetNotFound), wantStatus: http.StatusNotFound, wantError: "subscription_target_not_found"},
		{name: "self subscription", err: fmt.Errorf("%w: %w", usecase.ErrForbidden, models.ErrSelfSubscription), wantStatus: http.StatusForbidden, wantError: "own_author_subscription"},
		{name: "tier unavailable", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionTierUnavailable), wantStatus: http.StatusConflict, wantError: "subscription_tier_unavailable"},
		{name: "subscription price changed", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionPriceChanged), wantStatus: http.StatusConflict, wantError: "subscription_price_changed"},
		{name: "subscription changed", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionChanged), wantStatus: http.StatusConflict, wantError: "subscription_changed"},
		{name: "post access changed", err: errors.Join(usecase.ErrConflict, models.ErrSubscriptionPostAccessChanged), wantStatus: http.StatusConflict, wantError: "post_access_changed"},
		{name: "request key conflict", err: errors.Join(usecase.ErrConflict, models.ErrIdempotencyKeyReused), wantStatus: http.StatusConflict, wantError: "request_key_conflict"},
		{name: "generic conflict remains unchanged", err: usecase.ErrConflict, wantStatus: http.StatusConflict, wantError: "conflict"},
		{name: "deadline exceeded", err: context.DeadlineExceeded, wantStatus: http.StatusServiceUnavailable, wantError: "service unavailable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			handleError(context.Background(), nil, rec, "test", tt.err)

			require.Equal(t, tt.wantStatus, rec.Code)
			var body response.ErrorResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, tt.wantError, body.Error)
		})
	}
}
