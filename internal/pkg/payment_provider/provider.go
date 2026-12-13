package paymentprovider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultYooKassaAPIURL  = "https://api.yookassa.ru/v3"
	DefaultYooKassaTimeout = 30 * time.Second
)

type ProvidersConfig struct {
	Active    string         `mapstructure:"active"`
	YooKassa  YooKassaConfig `mapstructure:"yookassa"`
	BatchSize int            `mapstructure:"batch_size"`
}

type YooKassaConfig struct {
	APIURL    string        `mapstructure:"api_url"`
	ReturnURL string        `mapstructure:"return_url"`
	Timeout   time.Duration `mapstructure:"timeout"`
	ShopID    string        `mapstructure:"shop_id"`
	SecretKey string        `mapstructure:"secret_key"`
}

func DefaultConfig() ProvidersConfig {
	return ProvidersConfig{
		Active:    "mock",
		BatchSize: 100,
		YooKassa: YooKassaConfig{
			APIURL:  DefaultYooKassaAPIURL,
			Timeout: DefaultYooKassaTimeout,
		},
	}
}

func (c ProvidersConfig) Validate() error {
	if c.BatchSize <= 0 {
		return fmt.Errorf("monetization providers: batch_size must be positive, got %d", c.BatchSize)
	}

	switch c.Active {
	case "", "mock":
		return nil
	case "yookassa":
		return c.YooKassa.Validate()
	default:
		return fmt.Errorf("monetization providers: active provider must be one of mock or yookassa, got %q", c.Active)
	}
}

func (c YooKassaConfig) Validate() error {
	var errs []error

	if c.ShopID == "" {
		errs = append(errs, errors.New("yookassa: shop_id must not be empty"))
	}
	if c.SecretKey == "" {
		errs = append(errs, errors.New("yookassa: secret_key must not be empty"))
	}
	if c.ReturnURL == "" {
		errs = append(errs, errors.New("yookassa: return_url must not be empty"))
	} else {
		u, err := url.Parse(c.ReturnURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, fmt.Errorf("yookassa: return_url must be an absolute HTTP(S) URL, got %q", c.ReturnURL))
		}
	}
	if c.APIURL == "" {
		c.APIURL = DefaultYooKassaAPIURL
	}
	u, err := url.Parse(c.APIURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		errs = append(errs, fmt.Errorf("yookassa: api_url must be an absolute HTTP(S) URL, got %q", c.APIURL))
	}
	if c.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("yookassa: timeout must be positive, got %s", c.Timeout))
	}

	return errors.Join(errs...)
}

const (
	StatusPending           = "pending"
	StatusSucceeded         = "succeeded"
	StatusCanceled          = "canceled"
	StatusNotFound          = "not_found"
	WebhookPaymentSucceeded = "payment." + StatusSucceeded
	WebhookPaymentCanceled  = "payment." + StatusCanceled
)

type ChargeStatus string

const (
	ChargePending   ChargeStatus = StatusPending
	ChargeSucceeded ChargeStatus = StatusSucceeded
	ChargeCanceled  ChargeStatus = StatusCanceled
	ChargeNotFound  ChargeStatus = StatusNotFound
)

type ChargeRequest struct {
	PaymentOrderID    uuid.UUID
	AmountMinor       int64
	Currency          string
	ProviderMethodID  *string
	SavePaymentMethod bool
}

type ChargeResult struct {
	PaymentOrderID  uuid.UUID
	Status          ChargeStatus
	ProviderStatus  string
	ExternalID      string
	AmountMinor     int64
	Currency        string
	FailureReason   string
	ConfirmationURL string
	CompletedAt     time.Time
	PaymentMethod   *SavedPaymentMethod
}

type SavedPaymentMethod struct {
	Saved           bool
	ID              string
	Type            string
	Title           *string
	CardFirst6      *string
	CardLast4       *string
	CardType        *string
	CardExpiryMonth *int16
	CardExpiryYear  *int16
}

var ErrSearchInProgress = errors.New("provider search continues on the next page")

type Provider interface {
	Name() string
	Charge(ctx context.Context, req ChargeRequest) (*ChargeResult, error)
	GetPaymentStatus(ctx context.Context, providerPaymentID string) (*ChargeResult, error)
}

type PaymentFinder interface {
	FindPayment(ctx context.Context, orderID uuid.UUID, createdAt time.Time, limit int) (*ChargeResult, error)
}

type RefundRequest struct {
	RefundID          uuid.UUID
	ProviderPaymentID string
	AmountMinor       int64
	Currency          string
	Reason            string
}

type RefundResult struct {
	RefundID          uuid.UUID
	ExternalID        string
	ProviderPaymentID string
	AmountMinor       int64
	Currency          string
	ProviderStatus    string
	FailureReason     string
}

type RefundProvider interface {
	CreateRefund(ctx context.Context, req RefundRequest) (*RefundResult, error)
	GetRefundStatus(ctx context.Context, providerRefundID string) (*RefundResult, error)
	FindRefund(ctx context.Context, req RefundRequest, startedAt time.Time, limit int) (*RefundResult, error)
}
