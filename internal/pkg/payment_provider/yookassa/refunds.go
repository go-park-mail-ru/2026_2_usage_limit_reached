package yookassa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
	"github.com/mailru/easyjson"
)

//easyjson:json
type CreateRefundRequest struct {
	PaymentID   string            `json:"payment_id"`
	Amount      Amount            `json:"amount"`
	Description string            `json:"description,omitempty"`
	Metadata    map[string]string `json:"metadata"`
}

//easyjson:json
type Refund struct {
	ID                  string               `json:"id"`
	PaymentID           string               `json:"payment_id"`
	Status              string               `json:"status"`
	Amount              Amount               `json:"amount"`
	Metadata            map[string]string    `json:"metadata"`
	CancellationDetails *CancellationDetails `json:"cancellation_details,omitempty"`
}

//easyjson:json
type RefundList struct {
	Items      []Refund `json:"items"`
	NextCursor string   `json:"next_cursor"`
}

func (c *Client) CreateRefund(ctx context.Context, idempotenceKey string, refund CreateRefundRequest) (*Refund, error) {
	if idempotenceKey == "" {
		return nil, errors.New("yookassa client: missing refund idempotence key")
	}
	body, err := easyjson.Marshal(refund)
	if err != nil {
		return nil, fmt.Errorf("encode refund: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("refunds"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotence-Key", idempotenceKey)
	if err := c.verifyTestAccount(ctx, false); err != nil {
		return nil, err
	}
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
	req, err := c.listRequest(ctx, "refunds", since, until, cursor, url.Values{"payment_id": {paymentID}})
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
	since := startedAt.Add(-time.Minute)
	return findObject(ctx, p.client, "refunds", req.RefundID, limit,
		func(ctx context.Context, until time.Time, cursor string) ([]string, string, error) {
			list, err := p.client.ListRefunds(ctx, req.ProviderPaymentID, since, until, cursor)
			if err != nil {
				return nil, "", err
			}
			var matches []string
			for _, item := range list.Items {
				if item.Metadata["refund_id"] == req.RefundID.String() {
					if item.PaymentID != req.ProviderPaymentID {
						return nil, "", errors.New("invalid matching refunds object")
					}
					matches = append(matches, item.ID)
				}
			}
			return matches, list.NextCursor, nil
		},
		func(ctx context.Context, match string) (*paymentprovider.RefundResult, error) {
			if match == "" {
				return &paymentprovider.RefundResult{ProviderStatus: paymentprovider.StatusNotFound}, nil
			}
			return p.GetRefundStatus(ctx, match)
		},
	)
}
