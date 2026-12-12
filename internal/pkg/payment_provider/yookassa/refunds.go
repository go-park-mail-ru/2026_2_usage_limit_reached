package yookassa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

type CreateRefundRequest struct {
	PaymentID   string            `json:"payment_id"`
	Amount      Amount            `json:"amount"`
	Description string            `json:"description,omitempty"`
	Metadata    map[string]string `json:"metadata"`
}

type Refund struct {
	ID                  string               `json:"id"`
	PaymentID           string               `json:"payment_id"`
	Status              string               `json:"status"`
	Amount              Amount               `json:"amount"`
	Metadata            map[string]string    `json:"metadata"`
	CancellationDetails *CancellationDetails `json:"cancellation_details,omitempty"`
}

type RefundList struct {
	Items      []Refund `json:"items"`
	NextCursor string   `json:"next_cursor"`
}

func (c *Client) CreateRefund(ctx context.Context, idempotenceKey string, refund CreateRefundRequest) (*Refund, error) {
	if idempotenceKey == "" {
		return nil, errors.New("yookassa client: missing refund idempotence key")
	}
	body, err := json.Marshal(refund)
	if err != nil {
		return nil, fmt.Errorf("encode refund: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("refunds"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotence-Key", idempotenceKey)
	var result Refund
	if err := c.doJSON(req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) GetRefund(ctx context.Context, refundID string) (*Refund, error) {
	if refundID == "" || strings.ContainsAny(refundID, `/\?#`) {
		return nil, errors.New("yookassa client: invalid refund ID")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint("refunds", refundID), nil)
	if err != nil {
		return nil, err
	}
	var result Refund
	if err := c.doJSON(req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *Client) ListRefunds(ctx context.Context, paymentID string, since, until time.Time, cursor string) (*RefundList, error) {
	endpoint, err := url.Parse(c.endpoint("refunds"))
	if err != nil {
		return nil, err
	}
	query := endpoint.Query()
	query.Set("payment_id", paymentID)
	query.Set("created_at.gte", since.UTC().Format(time.RFC3339Nano))
	query.Set("created_at.lte", until.UTC().Format(time.RFC3339Nano))
	query.Set("limit", "100")
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	var list RefundList
	if err := c.doJSON(req, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

func (p *Provider) CreateRefund(ctx context.Context, req paymentprovider.RefundRequest) (*paymentprovider.RefundResult, error) {
	if req.RefundID == uuid.Nil || req.ProviderPaymentID == "" || req.AmountMinor <= 0 {
		return nil, errors.New("yookassa provider: invalid refund request")
	}
	amount, err := formatAmount(req.AmountMinor, req.Currency)
	if err != nil {
		return nil, err
	}
	refund, err := p.client.CreateRefund(ctx, req.RefundID.String(), CreateRefundRequest{
		PaymentID: req.ProviderPaymentID, Amount: amount, Description: req.Reason,
		Metadata: map[string]string{"refund_id": req.RefundID.String()},
	})
	if err != nil {
		return nil, err
	}
	return mapRefund(refund)
}

func (p *Provider) GetRefundStatus(ctx context.Context, refundID string) (*paymentprovider.RefundResult, error) {
	refund, err := p.client.GetRefund(ctx, refundID)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return &paymentprovider.RefundResult{ProviderStatus: paymentprovider.StatusNotFound}, nil
		}
		return nil, err
	}
	return mapRefund(refund)
}

func mapRefund(refund *Refund) (*paymentprovider.RefundResult, error) {
	if refund == nil || refund.ID == "" || refund.PaymentID == "" || refund.Status == "" {
		return nil, errors.New("yookassa provider: incomplete refund response")
	}
	amount, err := parseAmount(refund.Amount)
	if err != nil {
		return nil, err
	}
	result := &paymentprovider.RefundResult{
		ExternalID:        refund.ID,
		ProviderPaymentID: refund.PaymentID,
		AmountMinor:       amount,
		Currency:          refund.Amount.Currency,
		ProviderStatus:    refund.Status,
	}
	if value, ok := refund.Metadata["refund_id"]; ok {
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil {
			return nil, errors.New("yookassa provider: invalid refund metadata")
		}
		result.RefundID = id
	}
	if refund.CancellationDetails != nil {
		result.FailureReason = refund.CancellationDetails.Reason
	}
	return result, nil
}

func (p *Provider) FindRefund(ctx context.Context, req paymentprovider.RefundRequest, startedAt time.Time, limit int) (*paymentprovider.RefundResult, error) {
	if req.RefundID == uuid.Nil || req.ProviderPaymentID == "" || startedAt.IsZero() || limit <= 0 {
		return nil, errors.New("yookassa provider: invalid refund search parameters")
	}
	if timeout := p.client.httpClient.Timeout; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	until := time.Now().UTC()
	cursor, refundID := "", ""
	seen := make(map[string]bool)
	for range limit {
		list, err := p.client.ListRefunds(ctx, req.ProviderPaymentID, startedAt.Add(-time.Minute), until, cursor)
		if err != nil {
			return nil, err
		}
		for _, item := range list.Items {
			if item.Metadata["refund_id"] != req.RefundID.String() {
				continue
			}
			if item.ID == "" || item.PaymentID != req.ProviderPaymentID || (refundID != "" && refundID != item.ID) {
				return nil, errors.New("yookassa provider: ambiguous refund search result")
			}
			refundID = item.ID
		}
		if list.NextCursor == "" {
			if refundID == "" {
				return &paymentprovider.RefundResult{ProviderStatus: paymentprovider.StatusNotFound}, nil
			}
			return p.GetRefundStatus(ctx, refundID)
		}
		if seen[list.NextCursor] {
			return nil, errors.New("yookassa provider: repeated refund search cursor")
		}
		seen[list.NextCursor] = true
		cursor = list.NextCursor
	}
	return nil, errors.New("yookassa provider: refund search page limit exceeded")
}
