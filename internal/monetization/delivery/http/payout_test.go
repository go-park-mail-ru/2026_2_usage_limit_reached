package handlers_test

import (
	"net/http"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	uc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPayoutMethodHandler(t *testing.T) {
	valid := `{"payout_token":"opaque.widget.token","last4":"1234","card_type":"Visa","consent":true}`
	for _, tt := range []struct {
		name, body            string
		authenticated, invoke bool
		err                   error
		status                int
	}{
		{
			name:          "widget token bound to authenticated author",
			body:          valid,
			authenticated: true,
			invoke:        true,
			status:        204,
		},
		{name: "authentication required", body: valid, status: 401},
		{name: "malformed JSON", body: `{`, authenticated: true, status: 400},
		{
			name:          "consent required",
			body:          `{"payout_token":"opaque.widget.token","last4":"1234","card_type":"Visa"}`,
			authenticated: true,
			status:        400,
		},
		{
			name:          "PAN cannot be a payout token",
			body:          `{"payout_token":"5555555555554477","last4":"4477","card_type":"Visa","consent":true}`,
			authenticated: true,
			status:        400,
		},
		{
			name:          "invalid card mask",
			body:          `{"payout_token":"opaque.widget.token","last4":"12345","card_type":"Visa","consent":true}`,
			authenticated: true,
			status:        400,
		},
		{
			name:          "not an author",
			body:          valid,
			authenticated: true,
			invoke:        true,
			err:           uc.ErrNotFound,
			status:        404,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router, m := newRouter(t)
			id := uuid.New()
			var session *uuid.UUID
			if tt.authenticated {
				session = &id
			}
			if tt.invoke {
				m.EXPECT().
					BindPayoutMethod(
						mock.Anything,
						id,
						dto.BindPayoutMethodRequest{PayoutToken: "opaque.widget.token", Last4: "1234", CardType: "Visa", Consent: true},
					).
					Return(tt.err).
					Once()
			}
			rec := serve(router, newRequest(http.MethodPut, "/profile/me/payout-method", tt.body, session))
			require.Equal(t, tt.status, rec.Code)
		})
	}
}

func TestPayoutSettingsAndRevokeHandler(t *testing.T) {
	router, m := newRouter(t)
	id := uuid.New()
	m.EXPECT().GetPayoutSettings(mock.Anything, id).
		Return(&dto.PayoutSettings{AccountID: "test-gateway", CommissionBPS: 300, MinPaymentMinor: 515}, nil).
		Once()
	rec := serve(router, newRequest(http.MethodGet, "/profile/me/payout-settings", "", &id))
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"commission_bps":300`)
	require.NotContains(t, rec.Body.String(), "secret_key")
	require.NotContains(t, rec.Body.String(), "payout_token")
	m.EXPECT().RevokePayoutMethod(mock.Anything, id).Return(nil).Once()
	rec = serve(router, newRequest(http.MethodDelete, "/profile/me/payout-method", "", &id))
	require.Equal(t, 204, rec.Code)
	m.EXPECT().GetAuthorPayouts(mock.Anything, id, 20).Return(&dto.PayoutListResponse{Items: []*dto.PayoutResponse{}}, nil).
		Once()
	rec = serve(router, newRequest(http.MethodGet, "/profile/me/payouts", "", &id))
	require.Equal(t, 200, rec.Code)
	rec = serve(router, newRequest(http.MethodGet, "/profile/me/payouts?limit=invalid", "", &id))
	require.Equal(t, 400, rec.Code)
}

func TestCreateAuthorPayoutHandler(t *testing.T) {
	key := uuid.New()
	for _, tt := range []struct {
		name, body            string
		authenticated, invoke bool
		err                   error
		status                int
	}{
		{name: "valid withdrawal", authenticated: true, invoke: true, status: 202},
		{name: "unauthenticated", status: 401},
		{name: "invalid JSON", body: `{`, authenticated: true, status: 400},
		{name: "missing request key", body: `{"amount_minor":500}`, authenticated: true, status: 400},
		{
			name:          "below provider minimum",
			body:          `{"amount_minor":499,"request_key":"` + key.String() + `"}`,
			authenticated: true,
			status:        400,
		},
		{
			name:          "exceeds provider maximum",
			body:          `{"amount_minor":50000001,"request_key":"` + key.String() + `"}`,
			authenticated: true,
			status:        400,
		},
		{
			name:          "insufficient balance",
			authenticated: true,
			invoke:        true,
			err:           dto.ErrInsufficientBalance,
			status:        409,
		},
		{
			name:          "no payout card",
			authenticated: true,
			invoke:        true,
			err:           dto.ErrPayoutMethodRequired,
			status:        409,
		},
		{
			name:          "not an author",
			authenticated: true,
			invoke:        true,
			err:           uc.ErrNotFound,
			status:        404,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router, m := newRouter(t)
			author := uuid.New()
			var session *uuid.UUID
			if tt.authenticated {
				session = &author
			}
			body := tt.body
			if body == "" {
				body = `{"amount_minor":500,"request_key":"` + key.String() + `"}`
			}
			if tt.invoke {
				var result *dto.PayoutResponse
				if tt.err == nil {
					result = &dto.PayoutResponse{ID: uuid.New(), AmountMinor: 500, Currency: "RUB", Status: "pending"}
				}
				m.EXPECT().CreateAuthorPayout(mock.Anything, author, dto.CreatePayoutRequest{AmountMinor: 500, RequestKey: key}).
					Return(result, tt.err).
					Once()
			}
			rec := serve(router, newRequest(http.MethodPost, "/profile/me/payouts", body, session))
			require.Equal(t, tt.status, rec.Code)
			if tt.status == 202 {
				require.Contains(t, rec.Body.String(), `"amount_minor":500`)
				require.Contains(t, rec.Body.String(), `"status":"pending"`)
				require.NotContains(t, rec.Body.String(), "payout_token")
			}
		})
	}
}

func TestAuthorBalanceHandler(t *testing.T) {
	for _, authenticated := range []bool{false, true} {
		t.Run(map[bool]string{false: "unauthenticated", true: "own balance"}[authenticated], func(t *testing.T) {
			router, m := newRouter(t)
			author := uuid.New()
			var session *uuid.UUID
			if authenticated {
				session = &author
				m.EXPECT().GetAuthorBalance(mock.Anything, author).
					Return(&dto.AuthorBalance{AvailableMinor: 9700, WithdrawnMinor: 1000, Currency: "RUB"}, nil).
					Once()
			}
			rec := serve(router, newRequest(http.MethodGet, "/profile/me/balance", "", session))
			if authenticated {
				require.Equal(t, 200, rec.Code)
				require.Contains(t, rec.Body.String(), `"available_minor":9700`)
				require.NotContains(t, rec.Body.String(), "reserved_minor")
				require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			} else {
				require.Equal(t, 401, rec.Code)
			}
		})
	}
}
