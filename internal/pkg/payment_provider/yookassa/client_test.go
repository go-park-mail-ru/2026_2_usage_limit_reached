package yookassa

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func testClient(t *testing.T, handler http.HandlerFunc, timeout time.Duration) *Client {
	t.Helper()
	return rawTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/me" {
			_, _ = w.Write([]byte(`{"test":true,"account_id":"test-shop","status":"enabled","payment_methods":["bank_card"]}`))
			return
		}
		handler(w, r)
	}, timeout)
}

func rawTestClient(t *testing.T, handler http.HandlerFunc, timeout time.Duration) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(paymentprovider.YooKassaConfig{APIURL: server.URL + "/v3", ShopID: "test-shop", SecretKey: "test-secret", Timeout: timeout}, slog.Default(), nil)
	require.NoError(t, err)
	return client
}

func TestProviderChargeRequest(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method *string
		save   bool
	}{
		{name: "redirect without consent"},
		{name: "redirect with consent", save: true},
		{name: "saved method", method: stringPtr("saved-method")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				shop, secret, ok := r.BasicAuth()
				require.True(t, ok)
				require.Equal(t, "test-shop", shop)
				require.Equal(t, "test-secret", secret)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/v3/payments", r.URL.Path)
				require.Equal(t, id.String(), r.Header.Get("Idempotence-Key"))
				require.Equal(t, "application/json", r.Header.Get("Content-Type"))
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, map[string]any{"value": "250.00", "currency": "RUB"}, body["amount"])
				require.Equal(t, true, body["capture"])
				require.Equal(t, map[string]any{"payment_order_id": id.String()}, body["metadata"])
				if tt.method != nil {
					require.Equal(t, *tt.method, body["payment_method_id"])
					require.NotContains(t, body, "confirmation")
					require.NotContains(t, body, "save_payment_method")
				} else {
					require.Equal(t, map[string]any{"type": "redirect", "return_url": "http://localhost:3000/payment/return?payment_order_id=" + id.String()}, body["confirmation"])
					if tt.save {
						require.Equal(t, true, body["save_payment_method"])
					} else {
						require.NotContains(t, body, "save_payment_method")
					}
				}
				_, _ = w.Write([]byte(`{"id":"payment-1","status":"pending","amount":{"value":"250.00","currency":"RUB"},"confirmation":{"confirmation_url":"https://example.test/confirm"}}`))
			}, time.Second)
			result, err := NewProvider(client, "http://localhost:3000/payment/return").Charge(context.Background(), paymentprovider.ChargeRequest{
				PaymentOrderID: id, AmountMinor: 25000, Currency: "RUB", ProviderMethodID: tt.method, SavePaymentMethod: tt.save,
			})
			require.NoError(t, err)
			require.Equal(t, paymentprovider.ChargePending, result.Status)
			require.Equal(t, "https://example.test/confirm", result.ConfirmationURL)
		})
	}
}

func TestClientGetPayment(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/v3/payments/payment-1", r.URL.Path)
		require.Empty(t, r.Header.Get("Idempotence-Key"))
		_, _ = w.Write([]byte(`{"id":"payment-1","status":"pending","amount":{"value":"250.00","currency":"RUB"}}`))
	}, time.Second)
	payment, err := client.GetPayment(context.Background(), "payment-1")
	require.NoError(t, err)
	require.Equal(t, "payment-1", payment.ID)
}

func TestClientErrors(t *testing.T) {
	for _, tt := range []struct {
		name     string
		status   int
		body     string
		apiError bool
		want     string
	}{
		{name: "API error", status: 400, body: `{"type":"error","id":"error-1","code":"invalid_request","description":"sensitive response"}`, apiError: true, want: "invalid_request"},
		{name: "server error without JSON", status: 502, body: "bad gateway", apiError: true, want: "HTTP 502"},
		{name: "invalid JSON", status: 200, body: "{", want: "decode response"},
		{name: "oversized response", status: 200, body: strings.Repeat("x", maxResponseBodySize+1), want: "exceeds"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}, time.Second)
			_, err := client.GetPayment(context.Background(), "payment-1")
			require.ErrorContains(t, err, tt.want)
			require.NotContains(t, err.Error(), "sensitive response")
			var apiErr *APIError
			require.Equal(t, tt.apiError, errors.As(err, &apiErr))
			if tt.apiError {
				require.Equal(t, tt.status, apiErr.StatusCode)
			}
		})
	}
}

func TestClientCancellation(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "context cancellation", true: "HTTP timeout"}[timeout], func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, 20*time.Millisecond)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if !timeout {
				cancel()
			}
			_, err := client.GetPayment(ctx, "payment-1")
			if timeout {
				require.ErrorIs(t, err, context.DeadlineExceeded)
			} else {
				require.ErrorIs(t, err, context.Canceled)
			}
		})
	}
}

func TestAmountConversion(t *testing.T) {
	for _, tt := range []struct {
		minor int64
		value string
	}{{0, "0.00"}, {1, "0.01"}, {99, "0.99"}, {25000, "250.00"}, {math.MaxInt64, "92233720368547758.07"}} {
		amount, err := formatAmount(tt.minor, "RUB")
		require.NoError(t, err)
		require.Equal(t, tt.value, amount.Value)
		minor, err := parseAmount(amount)
		require.NoError(t, err)
		require.Equal(t, tt.minor, minor)
	}
	for _, value := range []string{"", "-1.00", "1.001", "1.", "1.-1", "1.+1", "+1.00", "92233720368547758.08", "abc"} {
		_, err := parseAmount(Amount{Value: value, Currency: "RUB"})
		require.Error(t, err, value)
	}
	_, err := formatAmount(-1, "RUB")
	require.Error(t, err)
	_, err = formatAmount(100, "USD")
	require.Error(t, err)
	_, err = parseAmount(Amount{Value: "1.00", Currency: "USD"})
	require.Error(t, err)
}

func TestMapPayment(t *testing.T) {
	captured := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		status string
		want   paymentprovider.ChargeStatus
	}{
		{paymentprovider.StatusPending, paymentprovider.ChargePending}, {"waiting_for_capture", paymentprovider.ChargePending},
		{paymentprovider.StatusSucceeded, paymentprovider.ChargeSucceeded}, {paymentprovider.StatusCanceled, paymentprovider.ChargeCanceled}, {"future_status", paymentprovider.ChargePending},
	} {
		t.Run(tt.status, func(t *testing.T) {
			result, err := mapPayment(&Payment{
				ID: "payment-1", Status: tt.status, Paid: tt.status == paymentprovider.StatusSucceeded, Amount: Amount{Value: "250.00", Currency: "RUB"}, CapturedAt: &captured,
				CancellationDetails: &CancellationDetails{Party: "yoo_money", Reason: "insufficient_funds"},
				PaymentMethod:       &PaymentMethod{ID: "method-1", Type: "bank_card", Saved: true, Title: "Bank card", Card: &PaymentCard{First6: "123456", Last4: "1234", CardType: "Visa", ExpiryMonth: "12", ExpiryYear: "2030"}},
			})
			require.NoError(t, err)
			require.Equal(t, tt.want, result.Status)
			require.Equal(t, tt.status, result.ProviderStatus)
			require.Equal(t, int64(25000), result.AmountMinor)
			require.Equal(t, "RUB", result.Currency)
			require.Equal(t, captured, result.CompletedAt)
			require.Equal(t, "insufficient_funds", result.FailureReason)
			require.True(t, result.PaymentMethod.Saved)
			require.Equal(t, "method-1", result.PaymentMethod.ID)
			require.Equal(t, "123456", *result.PaymentMethod.CardFirst6)
			require.Equal(t, "1234", *result.PaymentMethod.CardLast4)
			require.Equal(t, int16(12), *result.PaymentMethod.CardExpiryMonth)
			require.Equal(t, int16(2030), *result.PaymentMethod.CardExpiryYear)
		})
	}
}

func TestProviderNotFound(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }, time.Second)
	result, err := NewProvider(client, "http://localhost:3000").GetPaymentStatus(context.Background(), "payment-1")
	require.NoError(t, err)
	require.Equal(t, paymentprovider.ChargeNotFound, result.Status)
}

func stringPtr(value string) *string { return &value }

func TestProviderChargeReturnURL(t *testing.T) {
	for _, tt := range []struct {
		name         string
		returnURL    string
		wantQuery    string
		wantFragment string
		wantErr      bool
	}{
		{name: "no query", returnURL: "http://localhost:3000/payment/return"},
		{name: "existing query", returnURL: "https://posty.example/payment/return?source=subscription", wantQuery: "source=subscription"},
		{name: "escaped and repeated query", returnURL: "https://posty.example/payment/return?label=a%26b&tag=one&tag=two", wantQuery: "label=a%26b&tag=one&tag=two"},
		{name: "replace existing order id", returnURL: "https://posty.example/payment/return?payment_order_id=old&payment_order_id=older&source=donation", wantQuery: "source=donation"},
		{name: "preserve fragment", returnURL: "https://posty.example/payment/return?source=donation#result", wantQuery: "source=donation", wantFragment: "result"},
		{name: "invalid URL", returnURL: "://invalid", wantErr: true},
		{name: "relative URL", returnURL: "/payment/return", wantErr: true},
		{name: "invalid query", returnURL: "https://posty.example/payment/return?source=%ZZ", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			var requests atomic.Int32
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var body CreatePaymentRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.NotNil(t, body.Confirmation)
				redirect, err := url.Parse(body.Confirmation.ReturnURL)
				require.NoError(t, err)
				original, err := url.Parse(tt.returnURL)
				require.NoError(t, err)
				require.Equal(t, original.Scheme, redirect.Scheme)
				require.Equal(t, original.Host, redirect.Host)
				require.Equal(t, original.Path, redirect.Path)
				require.Equal(t, tt.wantFragment, redirect.Fragment)
				query, err := url.ParseQuery(tt.wantQuery)
				require.NoError(t, err)
				query.Set("payment_order_id", id.String())
				require.Equal(t, query, redirect.Query())
				_, _ = w.Write([]byte(`{"id":"payment-1","status":"pending","amount":{"value":"1.00","currency":"RUB"}}`))
			}, time.Second)
			provider := NewProvider(client, tt.returnURL)
			req := paymentprovider.ChargeRequest{PaymentOrderID: id, AmountMinor: 100, Currency: "RUB"}
			for range 2 {
				_, err := provider.Charge(context.Background(), req)
				if tt.wantErr {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
			}
			if tt.wantErr {
				require.Zero(t, requests.Load())
			} else {
				require.Equal(t, int32(2), requests.Load())
			}
		})
	}
}

func TestProviderSavedMethodIdempotence(t *testing.T) {
	var keys []string
	var bodies []CreatePaymentRequest
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req CreatePaymentRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Nil(t, req.Confirmation)
		require.Equal(t, "saved-card", req.PaymentMethodID)
		keys = append(keys, r.Header.Get("Idempotence-Key"))
		bodies = append(bodies, req)
		require.NoError(t, json.NewEncoder(w).Encode(Payment{ID: "payment-" + r.Header.Get("Idempotence-Key"), Status: paymentprovider.StatusPending, Amount: Amount{Value: "250.00", Currency: "RUB"}}))
	}, time.Second)
	provider := NewProvider(client, "https://posty.example/payment/return")
	first, second := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{first, first, second} {
		_, err := provider.Charge(context.Background(), paymentprovider.ChargeRequest{PaymentOrderID: id, AmountMinor: 25000, Currency: "RUB", ProviderMethodID: stringPtr("saved-card")})
		require.NoError(t, err)
	}
	require.Equal(t, []string{first.String(), first.String(), second.String()}, keys)
	require.Equal(t, bodies[0], bodies[1])
	require.NotEqual(t, bodies[0].Metadata["payment_order_id"], bodies[2].Metadata["payment_order_id"])
}

func TestProviderPaymentMetadata(t *testing.T) {
	id := uuid.New()
	for _, tt := range []struct {
		name, value string
		wantErr     bool
	}{
		{name: "verified metadata is returned", value: id.String()},
		{name: "invalid metadata rejected", value: "not-an-order", wantErr: true},
		{name: "empty order UUID rejected", value: uuid.Nil.String(), wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.NoError(t, json.NewEncoder(w).Encode(Payment{ID: "provider-payment", Status: paymentprovider.StatusPending, Amount: Amount{Value: "250.00", Currency: "RUB"}, Metadata: map[string]string{"payment_order_id": tt.value}}))
			}, time.Second)
			result, err := NewProvider(client, "https://example.test/return").GetPaymentStatus(context.Background(), "provider-payment")
			if tt.wantErr {
				require.ErrorContains(t, err, "invalid payment order metadata")
			} else {
				require.NoError(t, err)
				require.Equal(t, id, result.PaymentOrderID)
			}
		})
	}
}

func TestProviderFindPayment(t *testing.T) {
	for _, tt := range []struct {
		name                                                                 string
		missing, duplicate, repeatedCursor, apiError, invalidJSON, oversized bool
	}{
		{name: "finds metadata on next page and verifies current payment"},
		{name: "no match remains unknown", missing: true},
		{name: "multiple payments for one order require investigation", duplicate: true},
		{name: "cyclic pagination is rejected", repeatedCursor: true},
		{name: "API error", apiError: true},
		{name: "invalid JSON", invalidJSON: true},
		{name: "oversized list", oversized: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, created := uuid.New(), time.Now().Add(-48*time.Hour).UTC()
			var listCalls, getCalls atomic.Int32
			client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				require.Empty(t, r.Header.Get("Idempotence-Key"))
				shop, key, ok := r.BasicAuth()
				require.True(t, ok)
				require.Equal(t, "test-shop", shop)
				require.Equal(t, "test-secret", key)
				if r.URL.Path != "/v3/payments" {
					getCalls.Add(1)
					require.Equal(t, "/v3/payments/recovered", r.URL.Path)
					require.NoError(t, json.NewEncoder(w).Encode(Payment{ID: "recovered", Status: paymentprovider.StatusPending, Amount: Amount{Value: "250.00", Currency: "RUB"}, Metadata: map[string]string{"payment_order_id": id.String()}}))
					return
				}
				listCalls.Add(1)
				require.Equal(t, "100", r.URL.Query().Get("limit"))
				require.Equal(t, created.Add(-time.Minute).Format(time.RFC3339Nano), r.URL.Query().Get("created_at.gte"))
				until, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("created_at.lte"))
				require.NoError(t, err)
				require.WithinDuration(t, time.Now(), until, time.Second)
				if tt.apiError {
					w.WriteHeader(503)
					_, _ = w.Write([]byte(`{"code":"internal_server_error"}`))
					return
				}
				if tt.invalidJSON {
					_, _ = w.Write([]byte(`{`))
					return
				}
				if tt.oversized {
					_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBodySize+1)))
					return
				}
				list := PaymentList{}
				if r.URL.Query().Get("cursor") == "" {
					list.NextCursor = "next/+?"
					list.Items = []Payment{{ID: "other", Metadata: map[string]string{"payment_order_id": uuid.NewString()}}}
					if tt.duplicate {
						list.Items = append(list.Items, Payment{ID: "duplicate", Metadata: map[string]string{"payment_order_id": id.String()}})
					}
				} else {
					require.Equal(t, "next/+?", r.URL.Query().Get("cursor"))
					if !tt.missing {
						list.Items = []Payment{{ID: "recovered", Metadata: map[string]string{"payment_order_id": id.String()}}}
					}
					if tt.repeatedCursor {
						list.NextCursor = "next/+?"
					}
				}
				require.NoError(t, json.NewEncoder(w).Encode(list))
			}, time.Second)
			res, err := NewProvider(client, "https://example.test/return").FindPayment(context.Background(), id, created, 100)
			if tt.duplicate || tt.repeatedCursor || tt.apiError || tt.invalidJSON || tt.oversized {
				require.Error(t, err)
				require.Zero(t, getCalls.Load())
			} else if tt.missing {
				require.NoError(t, err)
				require.Equal(t, paymentprovider.ChargeNotFound, res.Status)
				require.Zero(t, getCalls.Load())
			} else {
				require.NoError(t, err)
				require.Equal(t, "recovered", res.ExternalID)
				require.Equal(t, id, res.PaymentOrderID)
				require.Equal(t, int32(1), getCalls.Load())
			}
		})
	}
}

func TestProviderFindPaymentCancellation(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, 20*time.Millisecond)
	_, err := NewProvider(client, "https://example.test/return").FindPayment(context.Background(), uuid.New(), time.Now().Add(-48*time.Hour), 100)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = NewProvider(client, "https://example.test/return").FindPayment(ctx, uuid.New(), time.Now(), 100)
	require.ErrorIs(t, err, context.Canceled)
}
