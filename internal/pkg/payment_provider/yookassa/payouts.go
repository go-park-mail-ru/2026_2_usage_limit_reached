package yookassa

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
	"github.com/mailru/easyjson"
)

type PayoutProvider struct{ client *Client }

func NewPayoutProvider(client *Client) *PayoutProvider {
	return &PayoutProvider{client: client}
}

func (p *PayoutProvider) Name() string {
	return "yookassa"
}

//easyjson:json
type CreatePayoutRequest struct {
	Amount      Amount            `json:"amount"`
	PayoutToken string            `json:"payout_token"`
	Description string            `json:"description"`
	Metadata    map[string]string `json:"metadata"`
}

//easyjson:json
type PayoutDestination struct {
	Type string `json:"type"`
}

//easyjson:json
type Payout struct {
	Destination         PayoutDestination    `json:"payout_destination"`
	ID                  string               `json:"id"`
	Amount              Amount               `json:"amount"`
	Status              string               `json:"status"`
	Metadata            map[string]string    `json:"metadata"`
	SucceededAt         *time.Time           `json:"succeeded_at"`
	Test                bool                 `json:"test"`
	CancellationDetails *CancellationDetails `json:"cancellation_details"`
}

//easyjson:json
type payoutList struct {
	Items      []Payout `json:"items"`
	NextCursor string   `json:"next_cursor"`
}

func (p *PayoutProvider) CheckGateway(ctx context.Context) error {
	return p.client.verifyTestAccount(ctx, true)
}

func (p *PayoutProvider) CreatePayout(ctx context.Context, data payoutprovider.Request) (*payoutprovider.Result, error) {
	if data.OrderID == uuid.Nil ||
		data.PayoutToken == "" ||
		data.AmountMinor < payoutprovider.MinAmountMinor ||
		data.AmountMinor > payoutprovider.MaxAmountMinor {
		return nil, errors.New("invalid payout request")
	}
	amount, err := formatAmount(data.AmountMinor, data.Currency)
	if err != nil {
		return nil, err
	}
	if err := p.CheckGateway(ctx); err != nil {
		return nil, err
	}
	body, err := easyjson.Marshal(CreatePayoutRequest{
		Amount:      amount,
		PayoutToken: data.PayoutToken,
		Description: "Posty payout " + data.OrderID.String(),
		Metadata:    map[string]string{"payout_order_id": data.OrderID.String()},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.client.endpoint("payouts"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotence-Key", data.OrderID.String())
	var payout Payout
	if err := p.client.doJSON(req, &payout); err != nil {
		return nil, err
	}
	return mapPayout(&payout)
}

func (p *PayoutProvider) GetPayoutStatus(ctx context.Context, id string) (*payoutprovider.Result, error) {
	if id == "" || strings.ContainsAny(id, `/\?#`) {
		return nil, errors.New("invalid payout ID")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.client.endpoint("payouts", id), nil)
	if err != nil {
		return nil, err
	}
	var payout Payout
	if err := p.client.doJSON(req, &payout); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return &payoutprovider.Result{ProviderStatus: payoutprovider.StatusNotFound}, nil
		}
		return nil, err
	}
	return mapPayout(&payout)
}

func mapPayout(payout *Payout) (*payoutprovider.Result, error) {
	if payout == nil || payout.ID == "" || payout.Status == "" || !payout.Test || payout.Destination.Type != "bank_card" {
		return nil, errors.New("invalid test payout response")
	}
	amount, err := parseAmount(payout.Amount)
	if err != nil {
		return nil, err
	}
	orderID, err := uuid.Parse(payout.Metadata["payout_order_id"])
	if err != nil || orderID == uuid.Nil {
		return nil, errors.New("invalid payout metadata")
	}
	if payout.Status == payoutprovider.StatusSucceeded && (payout.SucceededAt == nil || payout.SucceededAt.IsZero()) {
		return nil, errors.New("successful payout has no completion time")
	}
	result := &payoutprovider.Result{
		OrderID:        orderID,
		ExternalID:     payout.ID,
		AmountMinor:    amount,
		Currency:       payout.Amount.Currency,
		ProviderStatus: payout.Status,
		CompletedAt:    payout.SucceededAt,
	}
	if payout.CancellationDetails != nil {
		result.FailureReason = payout.CancellationDetails.Reason
	}
	return result, nil
}

func (p *PayoutProvider) FindPayout(ctx context.Context, orderID uuid.UUID, startedAt time.Time, limit int) (*payoutprovider.Result, error) {
	if orderID == uuid.Nil || startedAt.IsZero() || limit <= 0 {
		return nil, errors.New("invalid payout search parameters")
	}
	since := startedAt.Add(-time.Minute)
	return findObject(ctx, p.client, "payouts", orderID, limit,
		func(ctx context.Context, until time.Time, cursor string) ([]string, string, error) {
			req, err := p.client.listRequest(ctx, "payouts", since, until, cursor, nil)
			if err != nil {
				return nil, "", err
			}
			var list payoutList
			if err := p.client.doJSON(req, &list); err != nil {
				return nil, "", err
			}
			var matches []string
			for _, item := range list.Items {
				if item.Metadata["payout_order_id"] == orderID.String() {
					if !item.Test {
						return nil, "", errors.New("invalid matching payouts object")
					}
					matches = append(matches, item.ID)
				}
			}
			return matches, list.NextCursor, nil
		},
		func(ctx context.Context, match string) (*payoutprovider.Result, error) {
			if match == "" {
				return &payoutprovider.Result{ProviderStatus: payoutprovider.StatusNotFound}, nil
			}
			return p.GetPayoutStatus(ctx, match)
		},
	)
}
