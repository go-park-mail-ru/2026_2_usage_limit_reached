package handlers_test

import (
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"net/http"
	"strings"
	"testing"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http/mock_delivery_http"
	httprouter "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http/router"
	uc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestYooKassaWebhookHandler(t *testing.T) {
	valid := `{"type":"notification","event":"payment.succeeded","object":{"id":"provider-payment","status":"canceled","metadata":{"payment_order_id":"untrusted"},"amount":{"value":"0.01","currency":"USD"}}}`
	for _, tt := range []struct {
		name, body string
		invoke     bool
		ucErr      error
		status     int
	}{
		{name: "accepts notification without user session", body: valid, invoke: true, status: 200},
		{name: "invalid JSON", body: "{", status: 400},
		{name: "wrong type", body: `{"type":"payment","event":"payment.succeeded","object":{"id":"provider-payment"}}`, status: 400},
		{name: "missing event", body: `{"type":"notification","object":{"id":"provider-payment"}}`, status: 400},
		{name: "missing object id", body: `{"type":"notification","event":"payment.succeeded","object":{}}`, status: 400},
		{name: "capture event is unsupported", body: `{"type":"notification","event":"payment.waiting_for_capture","object":{"id":"provider-payment"}}`, status: 400},
		{name: "unsupported event", body: `{"type":"notification","event":"refund.succeeded","object":{"id":"provider-payment"}}`, status: 400},
		{name: "payment id with path", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"../payment"}}`, status: 400},
		{name: "payment id with backslash", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"payment\\id"}}`, status: 400},
		{name: "payment id with query", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"payment?id"}}`, status: 400},
		{name: "payment id with fragment", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"payment#id"}}`, status: 400},
		{name: "whitespace payment id", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"   "}}`, status: 400},
		{name: "too long payment id", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"` + strings.Repeat("a", 65) + `"}}`, status: 400},
		{name: "trailing JSON", body: valid + `{}`, status: 400},
		{name: "oversized JSON", body: `{"type":"notification","event":"payment.succeeded","object":{"id":"provider-payment"},"padding":"` + strings.Repeat("x", 1<<20) + `"}`, status: 400},
		{name: "provider verification failed", body: valid, invoke: true, ucErr: uc.ErrValidation, status: 400},
		{name: "payment not found", body: valid, invoke: true, ucErr: uc.ErrNotFound, status: 404},
		{name: "conflicting result must be retried", body: valid, invoke: true, ucErr: uc.ErrConflict, status: 409},
		{name: "database or API unavailable", body: valid, invoke: true, ucErr: errTechnical, status: 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router, m := newRouter(t)
			if tt.invoke {
				m.EXPECT().HandleYooKassaWebhook(mock.Anything, paymentprovider.WebhookPaymentSucceeded, "provider-payment").Return(tt.ucErr).Once()
			}
			rec := serve(router, newRequest(http.MethodPost, "/webhooks/yookassa", tt.body, nil))
			require.Equal(t, tt.status, rec.Code)
		})
	}
}

func TestYooKassaWebhookRouteBypassesBrowserMiddleware(t *testing.T) {
	m := mock_delivery_http.NewMockMonetizationUsecase(t)
	root := mux.NewRouter()
	httprouter.RegisterWebhookRoutes(root, handlers.NewYooKassaWebhookHandler(m, testutils.SetupValidator(), testutils.SetupLogger()))
	browser := root.NewRoute().Subrouter()
	browser.Use(middleware.CSRFMiddleware(csrf.NewManager(csrf.DefaultConfig())))
	browser.HandleFunc("/webhooks/yookassa", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }).Methods(http.MethodPost)
	m.EXPECT().HandleYooKassaWebhook(mock.Anything, paymentprovider.WebhookPaymentCanceled, "provider-payment").Return(nil).Once()
	rec := serve(root, newRequest(http.MethodPost, "/webhooks/yookassa", `{"type":"notification","event":"payment.canceled","object":{"id":"provider-payment"}}`, nil))
	require.Equal(t, http.StatusOK, rec.Code)
}
