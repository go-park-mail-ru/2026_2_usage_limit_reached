package yookassa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/mailru/easyjson"
)

const maxResponseBodySize = 1 << 20

type Client struct {
	search          SearchStore
	shopVerified    atomic.Bool
	gatewayVerified atomic.Bool
	logger          *slog.Logger
	baseURL         *url.URL
	shopID          string
	secretKey       string
	httpClient      *http.Client
}

func NewClient(cfg paymentprovider.YooKassaConfig, logger *slog.Logger, search SearchStore) (*Client, error) {
	if cfg.APIURL == "" {
		cfg.APIURL = paymentprovider.DefaultYooKassaAPIURL
	}
	baseURL, err := url.Parse(cfg.APIURL)
	if err != nil {
		return nil, fmt.Errorf("yookassa client: parse api url: %w", err)
	}

	return &Client{
		search:    search,
		logger:    logger,
		baseURL:   baseURL,
		shopID:    cfg.ShopID,
		secretKey: cfg.SecretKey,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}, nil
}

func (c *Client) CreatePayment(ctx context.Context, idempotenceKey string, payment CreatePaymentRequest) (*Payment, error) {
	if idempotenceKey == "" {
		return nil, errors.New("yookassa client: idempotence key must not be empty")
	}

	body, err := easyjson.Marshal(payment)
	if err != nil {
		return nil, fmt.Errorf("yookassa client: encode create payment request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.endpoint("payments"),
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("yookassa client: create payment request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotence-Key", idempotenceKey)

	if err := c.verifyTestAccount(ctx, false); err != nil {
		return nil, err
	}
	return c.do(req)
}

func (c *Client) GetPayment(ctx context.Context, paymentID string) (*Payment, error) {
	if paymentID == "" || strings.ContainsAny(paymentID, `/\?#`) {
		return nil, errors.New("yookassa client: payment id must be a non-empty path segment")
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.endpoint("payments", paymentID),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("yookassa client: create get payment request: %w", err)
	}

	return c.do(req)
}

func (c *Client) ListPayments(ctx context.Context, since, until time.Time, cursor string) (*PaymentList, error) {
	req, err := c.listRequest(ctx, "payments", since, until, cursor, nil)
	if err != nil {
		return nil, fmt.Errorf("yookassa client: list request: %w", err)
	}
	var list PaymentList
	if err := c.doJSON(req, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

func (c *Client) listRequest(ctx context.Context, resource string, since, until time.Time, cursor string, filters url.Values) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(resource), nil)
	if err != nil {
		return nil, err
	}
	query := req.URL.Query()
	for key, values := range filters {
		for _, value := range values {
			query.Add(key, value)
		}
	}
	query.Set("created_at.gte", since.UTC().Format(time.RFC3339Nano))
	query.Set("created_at.lte", until.UTC().Format(time.RFC3339Nano))
	query.Set("limit", "100")
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	req.URL.RawQuery = query.Encode()
	return req, nil
}

func (c *Client) do(req *http.Request) (*Payment, error) {
	var payment Payment
	if err := c.doJSON(req, &payment); err != nil {
		return nil, err
	}
	return &payment, nil
}

func (c *Client) doJSON(req *http.Request, target easyjson.Unmarshaler) (requestErr error) {
	started := time.Now()
	status := 0
	defer func() {
		level := slog.LevelDebug
		if requestErr != nil {
			level = slog.LevelWarn
		}
		resource, _, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, strings.TrimRight(c.baseURL.Path, "/")+"/"), "/")
		c.logger.Log(req.Context(), level, "YooKassa API request", "method", req.Method, "resource", resource, "http_status", status, "duration", time.Since(started))
	}()

	req.SetBasicAuth(c.shopID, c.secretKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("yookassa client: %s %s: %w", req.Method, req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	status = resp.StatusCode

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodySize+1))
	if err != nil {
		return fmt.Errorf("yookassa client: read response: %w", err)
	}
	if len(body) > maxResponseBodySize {
		return fmt.Errorf("yookassa client: response body exceeds %d bytes", maxResponseBodySize)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return newAPIError(resp.StatusCode, body)
	}

	if err := easyjson.Unmarshal(body, target); err != nil {
		return fmt.Errorf("yookassa client: decode response: %w", err)
	}

	return nil
}

func (c *Client) endpoint(path ...string) string {
	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/" + strings.Join(path, "/")
	endpoint.RawPath = ""
	return endpoint.String()
}

//easyjson:json
type APIError struct {
	StatusCode  int    `json:"-"`
	Type        string `json:"type"`
	ID          string `json:"id"`
	Code        string `json:"code"`
	Description string `json:"description"`
	Parameter   string `json:"parameter"`
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("yookassa API: HTTP %d: %s", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("yookassa API: HTTP %d", e.StatusCode)
}

func newAPIError(statusCode int, body []byte) *APIError {
	apiErr := &APIError{StatusCode: statusCode}
	_ = easyjson.Unmarshal(body, apiErr)
	return apiErr
}

func (c *Client) verifyTestAccount(ctx context.Context, payout bool) error {
	verified := &c.shopVerified
	if payout {
		verified = &c.gatewayVerified
	}
	if verified.Load() {
		return nil
	}
	if err := c.checkAccount(ctx, payout); err != nil {
		return err
	}
	verified.Store(true)
	return nil
}

//easyjson:json
type accountResponse struct {
	AccountID      string   `json:"account_id"`
	Status         string   `json:"status"`
	Test           bool     `json:"test"`
	PaymentMethods []string `json:"payment_methods"`
	PayoutMethods  []string `json:"payout_methods"`
}

func (c *Client) checkAccount(ctx context.Context, payout bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint("me"), nil)
	if err != nil {
		return err
	}
	var gateway accountResponse
	if err := c.doJSON(req, &gateway); err != nil {
		return err
	}
	if gateway.AccountID != c.shopID ||
		!gateway.Test ||
		gateway.Status != "enabled" ||
		(payout && !slices.Contains(gateway.PayoutMethods, "bank_card")) || (!payout && len(gateway.PaymentMethods) == 0) {
		return errors.New("unexpected YooKassa account, mode or available methods")
	}
	return nil
}
