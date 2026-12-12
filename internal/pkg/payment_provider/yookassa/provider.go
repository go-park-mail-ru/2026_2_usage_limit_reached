package yookassa

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
)

type Provider struct {
	client    *Client
	returnURL string
}

func NewProvider(client *Client, returnURL string) *Provider {
	return &Provider{client: client, returnURL: returnURL}
}

func (p *Provider) Name() string {
	return "yookassa"
}

func (p *Provider) Charge(ctx context.Context, req paymentprovider.ChargeRequest) (paymentprovider.ChargeResult, error) {
	amount, err := formatAmount(req.AmountMinor, req.Currency)
	if err != nil {
		return paymentprovider.ChargeResult{}, fmt.Errorf("yookassa provider: format amount: %w", err)
	}

	createRequest := CreatePaymentRequest{
		Amount:      amount,
		Capture:     true,
		Description: "Payment order " + req.PaymentOrderID.String(),
		Metadata: map[string]string{
			"payment_order_id": req.PaymentOrderID.String(),
		},
	}
	if req.ProviderMethodID != nil {
		createRequest.PaymentMethodID = *req.ProviderMethodID
	} else {
		returnURL, err := url.Parse(p.returnURL)
		if err != nil || returnURL.Host == "" || (returnURL.Scheme != "http" && returnURL.Scheme != "https") {
			return paymentprovider.ChargeResult{}, errors.New("yookassa provider: invalid return URL")
		}
		query, err := url.ParseQuery(returnURL.RawQuery)
		if err != nil {
			return paymentprovider.ChargeResult{}, errors.New("yookassa provider: invalid return URL query")
		}
		query.Set("payment_order_id", req.PaymentOrderID.String())
		returnURL.RawQuery = query.Encode()
		createRequest.Confirmation = &RedirectConfirmation{
			Type:      "redirect",
			ReturnURL: returnURL.String(),
		}
		createRequest.SavePaymentMethod = req.SavePaymentMethod
	}

	payment, err := p.client.CreatePayment(ctx, req.PaymentOrderID.String(), createRequest)
	if err != nil {
		return paymentprovider.ChargeResult{}, err
	}

	return mapPayment(payment)
}

func (p *Provider) GetPaymentStatus(ctx context.Context, providerPaymentID string) (paymentprovider.ChargeResult, error) {
	payment, err := p.client.GetPayment(ctx, providerPaymentID)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == 404 {
			return paymentprovider.ChargeResult{
				Status:         paymentprovider.ChargeNotFound,
				ProviderStatus: paymentprovider.StatusNotFound,
				FailureReason:  "payment not found by YooKassa",
			}, nil
		}
		return paymentprovider.ChargeResult{}, err
	}

	return mapPayment(payment)
}

func mapPayment(payment *Payment) (paymentprovider.ChargeResult, error) {
	if payment == nil {
		return paymentprovider.ChargeResult{}, errors.New("yookassa provider: empty payment response")
	}
	if payment.ID == "" {
		return paymentprovider.ChargeResult{}, errors.New("yookassa provider: payment response has no id")
	}
	if payment.Status == paymentprovider.StatusSucceeded && payment.CapturedAt == nil {
		return paymentprovider.ChargeResult{}, errors.New("yookassa provider: succeeded payment response has no captured_at")
	}

	amountMinor, err := parseAmount(payment.Amount)
	if err != nil {
		return paymentprovider.ChargeResult{}, fmt.Errorf("yookassa provider: parse payment amount: %w", err)
	}

	result := paymentprovider.ChargeResult{
		ProviderStatus:  payment.Status,
		ExternalID:      payment.ID,
		AmountMinor:     amountMinor,
		Currency:        payment.Amount.Currency,
		ConfirmationURL: confirmationURL(payment),
	}
	if rawID, ok := payment.Metadata["payment_order_id"]; ok {
		orderID, err := uuid.Parse(rawID)
		if err != nil || orderID == uuid.Nil {
			return paymentprovider.ChargeResult{}, errors.New("yookassa provider: invalid payment order metadata")
		}
		result.PaymentOrderID = orderID
	}
	if payment.CapturedAt != nil {
		result.CompletedAt = payment.CapturedAt.UTC()
	}
	if payment.CancellationDetails != nil {
		result.FailureReason = payment.CancellationDetails.Reason
		if result.FailureReason == "" {
			result.FailureReason = payment.CancellationDetails.Party
		}
	}
	if payment.PaymentMethod != nil {
		result.PaymentMethod = mapPaymentMethod(payment.PaymentMethod)
	}

	switch payment.Status {
	case paymentprovider.StatusPending:
		result.Status = paymentprovider.ChargePending
	case paymentprovider.StatusSucceeded:
		result.Status = paymentprovider.ChargeSucceeded
	case paymentprovider.StatusCanceled:
		result.Status = paymentprovider.ChargeCanceled
	default:
		result.Status = paymentprovider.ChargePending
	}

	return result, nil
}

func mapPaymentMethod(method *PaymentMethod) *paymentprovider.SavedPaymentMethod {
	result := &paymentprovider.SavedPaymentMethod{
		Saved: method.Saved,
		ID:    method.ID,
		Type:  method.Type,
		Title: util.StringPointer(method.Title),
	}
	if method.Card == nil {
		return result
	}

	result.CardFirst6 = util.StringPointer(method.Card.First6)
	result.CardLast4 = util.StringPointer(method.Card.Last4)
	result.CardType = util.StringPointer(method.Card.CardType)
	result.CardExpiryMonth = util.ParseOptionalInt16(method.Card.ExpiryMonth)
	result.CardExpiryYear = util.ParseOptionalInt16(method.Card.ExpiryYear)
	return result
}

func formatAmount(amountMinor int64, currency string) (Amount, error) {
	if currency != "RUB" {
		return Amount{}, fmt.Errorf("unsupported currency %q: only RUB is supported", currency)
	}
	if amountMinor < 0 {
		return Amount{}, fmt.Errorf("amount must not be negative: %d", amountMinor)
	}

	return Amount{
		Value:    fmt.Sprintf("%d.%02d", amountMinor/100, amountMinor%100),
		Currency: currency,
	}, nil
}

func parseAmount(amount Amount) (int64, error) {
	for _, digit := range amount.Value {
		if (digit < '0' || digit > '9') && digit != '.' {
			return 0, fmt.Errorf("invalid RUB amount %q", amount.Value)
		}
	}
	if amount.Currency != "RUB" {
		return 0, fmt.Errorf("unsupported currency %q: only RUB is supported", amount.Currency)
	}

	wholePart, fractionalPart, hasFraction := strings.Cut(amount.Value, ".")
	if wholePart == "" || (hasFraction && (fractionalPart == "" || len(fractionalPart) > 2)) {
		return 0, fmt.Errorf("invalid RUB amount %q", amount.Value)
	}

	whole, err := strconv.ParseInt(wholePart, 10, 64)
	if err != nil || whole < 0 {
		return 0, fmt.Errorf("invalid RUB amount %q", amount.Value)
	}

	fraction := int64(0)
	if hasFraction {
		if len(fractionalPart) == 1 {
			fractionalPart += "0"
		}
		fraction, err = strconv.ParseInt(fractionalPart, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid RUB amount %q", amount.Value)
		}
	}

	maxInt64 := int64(^uint64(0) >> 1)
	if whole > (maxInt64-fraction)/100 {
		return 0, fmt.Errorf("RUB amount %q overflows minor units", amount.Value)
	}

	return whole*100 + fraction, nil
}

func confirmationURL(payment *Payment) string {
	if payment.Confirmation == nil {
		return ""
	}
	return payment.Confirmation.ConfirmationURL
}
