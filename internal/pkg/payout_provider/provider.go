package payoutprovider

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

const (
	StatusPending         = "pending"
	StatusSucceeded       = "succeeded"
	StatusCanceled        = "canceled"
	StatusNotFound        = "not_found"
	MinAmountMinor  int64 = 500
	MaxAmountMinor  int64 = 50000000
)

type Config struct {
	CommissionBPS int           `mapstructure:"commission_bps"`
	APIURL        string        `mapstructure:"api_url"`
	Timeout       time.Duration `mapstructure:"timeout"`
	GatewayID     string        `mapstructure:"gateway_id"`
	SecretKey     string        `mapstructure:"secret_key"`
}

func DefaultConfig() Config {
	return Config{
		CommissionBPS: 300,
		APIURL:        paymentprovider.DefaultYooKassaAPIURL,
		Timeout:       paymentprovider.DefaultYooKassaTimeout,
	}
}

func (c Config) Validate() error {
	if c.CommissionBPS < 0 || c.CommissionBPS >= 10000 {
		return errors.New("payouts: commission_bps must be between 0 and 9999")
	}
	var errs []error
	if strings.TrimSpace(c.GatewayID) == "" {
		errs = append(errs, errors.New("payouts: gateway_id is required"))
	}
	if strings.TrimSpace(c.SecretKey) == "" {
		errs = append(errs, errors.New("payouts: secret_key is required"))
	}
	if c.APIURL == "" {
		c.APIURL = paymentprovider.DefaultYooKassaAPIURL
	}
	u, err := url.Parse(c.APIURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		errs = append(errs, errors.New("payouts: api_url must be absolute HTTP(S) URL"))
	}
	if c.Timeout <= 0 {
		errs = append(errs, errors.New("payouts: timeout must be positive"))
	}
	return errors.Join(errs...)
}

type Request struct {
	OrderID     uuid.UUID
	AmountMinor int64
	Currency    string
	PayoutToken string
}

type Result struct {
	OrderID        uuid.UUID
	ExternalID     string
	AmountMinor    int64
	Currency       string
	ProviderStatus string
	FailureReason  string
	CompletedAt    *time.Time
}

type Provider interface {
	CheckGateway(ctx context.Context) error
	Name() string
	CreatePayout(ctx context.Context, req Request) (*Result, error)
	GetPayoutStatus(ctx context.Context, id string) (*Result, error)
	FindPayout(ctx context.Context, orderID uuid.UUID, startedAt time.Time, limit int) (*Result, error)
}
