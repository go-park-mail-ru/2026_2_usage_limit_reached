package config

import (
	"errors"
	"fmt"
	"strings"

	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	outboxworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/outbox_worker/postgres"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	paymentworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_worker"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/grpcserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	"github.com/spf13/viper"
)

const DefaultConfigPath = "configs/monetization.yaml"

type Config struct {
	Monetization ServiceConfig              `mapstructure:"monetization"`
	Identity     identityclient.Config      `mapstructure:"identity"`
	RabbitMQ     rabbitmq.RabbitMQConfig    `mapstructure:"rabbitmq"`
	Postgres     postgres.PostgresConfig    `mapstructure:"postgres"`
	Log          logger.LoggerConfig        `mapstructure:"log"`
	CSRF         csrf.CSRFConfig            `mapstructure:"csrf"`
	CORS         middleware.CORSConfig      `mapstructure:"cors"`
	Validation   validator.ValidationConfig `mapstructure:"validation"`
	Metrics      metrics.Config             `mapstructure:"metrics"`
}

type ServiceConfig struct {
	OutboxWorker  outboxworker.Config             `mapstructure:"outbox_worker"`
	Payouts       payoutprovider.Config           `mapstructure:"payouts"`
	HTTP          httpserver.HTTPConfig           `mapstructure:"http"`
	GRPC          grpcserver.GRPCConfig           `mapstructure:"grpc"`
	PaymentWorker paymentworker.Config            `mapstructure:"payment_worker"`
	Providers     paymentprovider.ProvidersConfig `mapstructure:"providers"`
}

func DefaultConfig() Config {
	httpCfg := httpserver.DefaultConfig()
	httpCfg.Port = "8083"

	metricsCfg := metrics.DefaultConfig()
	metricsCfg.Port = "9103"

	return Config{
		Monetization: ServiceConfig{
			HTTP:          httpCfg,
			OutboxWorker:  outboxworker.DefaultConfig(),
			GRPC:          grpcserver.DefaultConfig(),
			PaymentWorker: paymentworker.DefaultConfig(),
			Providers:     paymentprovider.DefaultConfig(),
			Payouts:       payoutprovider.DefaultConfig(),
		},
		Identity:   identityclient.DefaultConfig(),
		Postgres:   postgres.DefaultConfig(),
		RabbitMQ:   rabbitmq.DefaultConfig(),
		Log:        logger.DefaultConfig(),
		CSRF:       csrf.DefaultConfig(),
		CORS:       middleware.DefaultCORSConfig(),
		Validation: validator.DefaultConfig(),
		Metrics:    metricsCfg,
	}
}

func (c Config) Validate() error {
	return errors.Join(
		c.Monetization.HTTP.Validate(),
		c.Monetization.GRPC.Validate(),
		c.Monetization.PaymentWorker.Validate(),
		c.Monetization.Providers.Validate(),
		c.Monetization.Payouts.Validate(),
		c.Identity.Validate(),
		c.Postgres.Validate(),
		c.RabbitMQ.Validate(),
		c.Monetization.OutboxWorker.Validate(),
		c.Log.Validate(),
		c.CSRF.Validate(),
		c.CORS.Validate(),
		c.Validation.Validate(),
		c.Metrics.Validate(),
	)
}

func Load(path string) (*Config, error) {
	v := viper.NewWithOptions(viper.ExperimentalBindStruct())
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config file %s: %w", path, err)
	}

	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	cfg := DefaultConfig()
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validate monetization config: %w", err)
	}

	return &cfg, nil
}
