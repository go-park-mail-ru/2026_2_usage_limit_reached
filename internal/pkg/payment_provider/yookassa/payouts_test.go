package yookassa

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func testPayout(id uuid.UUID, status string) Payout {
	p := Payout{
		ID:       "payout",
		Amount:   Amount{Value: "150.05", Currency: "RUB"},
		Status:   status,
		Metadata: map[string]string{"payout_order_id": id.String()},
		Test:     true,
	}
	p.Destination.Type = "bank_card"
	if status == provider.StatusSucceeded {
		now := time.Now().UTC()
		p.SucceededAt = &now
	}
	return p
}

func TestCreatePayoutUsesTestGatewayAndToken(t *testing.T) {
	for _, tt := range []struct {
		name                            string
		real, wrongID, disabled, noCard bool
	}{
		{name: "test gateway accepts payout"},
		{name: "real gateway cannot receive a POST", real: true},
		{name: "different account is rejected", wrongID: true},
		{name: "disabled gateway is rejected", disabled: true},
		{name: "unsupported destination is rejected", noCard: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			creates := 0
			client := rawTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				user, key, ok := r.BasicAuth()
				require.True(t, ok)
				require.Equal(t, "test-shop", user)
				require.Equal(t, "test-secret", key)
				if r.URL.Path == "/v3/me" {
					require.Equal(t, http.MethodGet, r.Method)
					account, status, methods := "test-shop", "enabled", []string{"bank_card"}
					if tt.wrongID {
						account = "different-gateway"
					}
					if tt.disabled {
						status = "disabled"
					}
					if tt.noCard {
						methods = []string{"yoo_money"}
					}
					require.NoError(t, json.NewEncoder(w).
						Encode(map[string]any{"account_id": account, "test": !tt.real, "status": status, "payout_methods": methods}))
					return
				}
				creates++
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/v3/payouts", r.URL.Path)
				require.Equal(t, id.String(), r.Header.Get("Idempotence-Key"))
				var body map[string]json.RawMessage
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				var amount Amount
				require.NoError(t, json.Unmarshal(body["amount"], &amount))
				require.Equal(t, Amount{Value: "150.05", Currency: "RUB"}, amount)
				require.JSONEq(t, `"opaque.token.for.payout"`, string(body["payout_token"]))
				require.NotContains(t, body, "payment_method_id")
				require.NotContains(t, body, "payout_destination_data")
				require.JSONEq(t, `{"payout_order_id":"`+id.String()+`"}`, string(body["metadata"]))
				require.NoError(t, json.NewEncoder(w).Encode(testPayout(id, provider.StatusPending)))
			}, time.Second)
			res, err := NewPayoutProvider(client).
				CreatePayout(context.Background(), provider.Request{OrderID: id, AmountMinor: 15005, Currency: "RUB", PayoutToken: "opaque.token.for.payout"})
			if tt.real || tt.wrongID || tt.disabled || tt.noCard {
				require.Error(t, err)
				require.Nil(t, res)
				require.Zero(t, creates)
			} else {
				require.NoError(t, err)
				require.Equal(t, id, res.OrderID)
				require.Equal(t, 1, creates)
			}
		})
	}
}

func TestPayoutResponseMapping(t *testing.T) {
	for _, tt := range []struct {
		name    string
		status  string
		mutate  func(*Payout)
		wantErr bool
	}{
		{name: "pending", status: provider.StatusPending},
		{name: "succeeded", status: provider.StatusSucceeded},
		{name: "canceled", status: provider.StatusCanceled},
		{name: "future status remains reconcilable", status: "future_status"},
		{
			name:   "real response is rejected",
			status: provider.StatusPending,
			mutate: func(p *Payout) {
				p.Test = false
			},
			wantErr: true,
		},
		{
			name:   "missing metadata",
			status: provider.StatusPending,
			mutate: func(p *Payout) {
				p.Metadata = nil
			},
			wantErr: true,
		},
		{
			name:   "missing completion",
			status: provider.StatusSucceeded,
			mutate: func(p *Payout) {
				p.SucceededAt = nil
			},
			wantErr: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			raw := testPayout(id, tt.status)
			if tt.mutate != nil {
				tt.mutate(&raw)
			}
			res, err := mapPayout(&raw)
			if tt.wantErr {
				require.Error(t, err)
				require.Nil(t, res)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.status, res.ProviderStatus)
				require.Equal(t, int64(15005), res.AmountMinor)
			}
		})
	}
}

func TestPayoutNotFoundAndCanceledContext(t *testing.T) {
	client := rawTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"code":"not_found"}`))
	}, time.Second)
	p := NewPayoutProvider(client)
	res, err := p.GetPayoutStatus(context.Background(), "unknown")
	require.NoError(t, err)
	require.Equal(t, provider.StatusNotFound, res.ProviderStatus)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err = p.GetPayoutStatus(ctx, "payout")
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, res)
}

func TestFindPayoutReadOnly(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		missing, duplicate, cycle bool
	}{
		{name: "finds payout using metadata and verifies latest state"},
		{name: "no match remains unknown", missing: true},
		{name: "multiple operations require reconciliation", duplicate: true},
		{name: "cyclic pagination is rejected", cycle: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, started := uuid.New(), time.Now().Add(-48*time.Hour).UTC()
			client := rawTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				if r.URL.Path == "/v3/payouts/payout" {
					require.NoError(t, json.NewEncoder(w).Encode(testPayout(id, provider.StatusSucceeded)))
					return
				}
				require.Equal(t, "/v3/payouts", r.URL.Path)
				require.Equal(t, started.Add(-time.Minute).Format(time.RFC3339Nano), r.URL.Query().Get("created_at.gte"))
				require.Equal(t, "100", r.URL.Query().Get("limit"))
				list := payoutList{}
				if r.URL.Query().Get("cursor") == "" {
					list.NextCursor = "next/+?"
					if tt.duplicate {
						p := testPayout(id, provider.StatusPending)
						p.ID = "duplicate"
						list.Items = []Payout{p}
					}
				} else {
					require.Equal(t, "next/+?", r.URL.Query().Get("cursor"))
					if !tt.missing {
						list.Items = []Payout{testPayout(id, provider.StatusPending)}
					}
					if tt.cycle {
						list.NextCursor = "next/+?"
					}
				}
				require.NoError(t, json.NewEncoder(w).Encode(list))
			}, time.Second)
			res, err := NewPayoutProvider(client).FindPayout(context.Background(), id, started, 100)
			if tt.duplicate || tt.cycle {
				require.Error(t, err)
				require.Nil(t, res)
			} else if tt.missing {
				require.NoError(t, err)
				require.Equal(t, provider.StatusNotFound, res.ProviderStatus)
			} else {
				require.NoError(t, err)
				require.Equal(t, provider.StatusSucceeded, res.ProviderStatus)
				require.Equal(t, id, res.OrderID)
			}
		})
	}
}
