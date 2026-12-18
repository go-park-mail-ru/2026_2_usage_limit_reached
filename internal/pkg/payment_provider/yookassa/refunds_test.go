package yookassa

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	provider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestProviderCreateRefund(t *testing.T) {
	for _, status := range []string{provider.StatusPending, provider.StatusSucceeded, provider.StatusCanceled, "future_status"} {
		t.Run(status, func(t *testing.T) {
			id := uuid.New()
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				user, key, ok := r.BasicAuth()
				require.True(t, ok)
				require.Equal(t, "test-shop", user)
				require.Equal(t, "test-secret", key)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/v3/refunds", r.URL.Path)
				require.Equal(t, id.String(), r.Header.Get("Idempotence-Key"))
				var body CreateRefundRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, "payment", body.PaymentID)
				require.Equal(t, Amount{Value: "150.05", Currency: "RUB"}, body.Amount)
				require.Equal(t, "author_unavailable", body.Description)
				require.Equal(t, id.String(), body.Metadata["refund_id"])
				require.NoError(t, json.NewEncoder(w).Encode(Refund{ID: "refund", PaymentID: "payment", Status: status, Amount: body.Amount, Metadata: body.Metadata, CancellationDetails: &CancellationDetails{Reason: "general_decline"}}))
			}, time.Second)
			res, err := NewProvider(client, "https://example.test/return").CreateRefund(context.Background(), provider.RefundRequest{RefundID: id, ProviderPaymentID: "payment", AmountMinor: 15005, Currency: "RUB", Reason: "author_unavailable"})
			require.NoError(t, err)
			require.Equal(t, id, res.RefundID)
			require.Equal(t, status, res.ProviderStatus)
			require.Equal(t, int64(15005), res.AmountMinor)
			require.Equal(t, "general_decline", res.FailureReason)
		})
	}
}

func TestProviderGetRefundErrors(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		code       int
		notFound   bool
	}{
		{name: "not found", code: 404, body: `{"code":"not_found"}`, notFound: true},
		{name: "API unavailable", code: 503, body: `{"code":"internal_server_error"}`},
		{name: "invalid JSON", code: 200, body: `{`},
		{name: "too large", code: 200, body: strings.Repeat("x", maxResponseBodySize+1)},
		{name: "malformed metadata", code: 200, body: `{"id":"refund","payment_id":"payment","status":"succeeded","amount":{"value":"150.05","currency":"RUB"},"metadata":{"refund_id":"invalid"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, "/v3/refunds/refund", r.URL.Path)
				w.WriteHeader(tt.code)
				_, _ = w.Write([]byte(tt.body))
			}, time.Second)
			res, err := NewProvider(client, "https://example.test/return").GetRefundStatus(context.Background(), "refund")
			if tt.notFound {
				require.NoError(t, err)
				require.Equal(t, provider.StatusNotFound, res.ProviderStatus)
			} else {
				require.Error(t, err)
				require.Nil(t, res)
			}
		})
	}
}

func TestProviderFindRefund(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		missing, duplicate, cycle bool
	}{
		{name: "finds refund on next page and checks current object"},
		{name: "no match remains unknown", missing: true},
		{name: "ambiguous refunds are rejected", duplicate: true},
		{name: "cyclic cursor is rejected", cycle: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, started := uuid.New(), time.Now().Add(-48*time.Hour).UTC()
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				if r.URL.Path == "/v3/refunds/refund" {
					require.NoError(t, json.NewEncoder(w).Encode(Refund{ID: "refund", PaymentID: "payment", Status: provider.StatusSucceeded, Amount: Amount{Value: "150.05", Currency: "RUB"}, Metadata: map[string]string{"refund_id": id.String()}}))
					return
				}
				require.Equal(t, "/v3/refunds", r.URL.Path)
				require.Equal(t, "payment", r.URL.Query().Get("payment_id"))
				require.Equal(t, started.Add(-time.Minute).Format(time.RFC3339Nano), r.URL.Query().Get("created_at.gte"))
				list := RefundList{}
				if r.URL.Query().Get("cursor") == "" {
					list.NextCursor = "next/+?"
					if tt.duplicate {
						list.Items = []Refund{{ID: "duplicate", PaymentID: "payment", Metadata: map[string]string{"refund_id": id.String()}}}
					}
				} else {
					require.Equal(t, "next/+?", r.URL.Query().Get("cursor"))
					if !tt.missing {
						list.Items = []Refund{{ID: "refund", PaymentID: "payment", Metadata: map[string]string{"refund_id": id.String()}}}
					}
					if tt.cycle {
						list.NextCursor = "next/+?"
					}
				}
				require.NoError(t, json.NewEncoder(w).Encode(list))
			}, time.Second)
			req := provider.RefundRequest{RefundID: id, ProviderPaymentID: "payment", AmountMinor: 15005, Currency: "RUB"}
			res, err := NewProvider(client, "https://example.test/return").FindRefund(context.Background(), req, started, 100)
			if tt.duplicate || tt.cycle {
				require.Error(t, err)
				require.Nil(t, res)
			} else if tt.missing {
				require.NoError(t, err)
				require.Equal(t, provider.StatusNotFound, res.ProviderStatus)
			} else {
				require.NoError(t, err)
				require.Equal(t, "refund", res.ExternalID)
				require.Equal(t, provider.StatusSucceeded, res.ProviderStatus)
			}
		})
	}
}

func TestProviderRefundContext(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, 20*time.Millisecond)
	p := NewProvider(client, "https://example.test/return")
	_, err := p.GetRefundStatus(context.Background(), "refund")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = p.CreateRefund(ctx, provider.RefundRequest{RefundID: uuid.New(), ProviderPaymentID: "payment", AmountMinor: 15000, Currency: "RUB"})
	require.ErrorIs(t, err, context.Canceled)
}
