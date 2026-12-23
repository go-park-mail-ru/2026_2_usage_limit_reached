package config

import (
	"errors"
	"fmt"
	"strings"

	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	monetizationclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/monetization"
	outboxworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/outbox_worker/postgres"
	expirationworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/post_expiration_worker"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/grpcserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/jwt"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/s3"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/spf13/viper"
)

const DefaultConfigPath = "configs/content.yaml"

type Config struct {
	Content      ServiceConfig              `mapstructure:"content"`
	Identity     identityclient.Config      `mapstructure:"identity"`
	Monetization monetizationclient.Config  `mapstructure:"monetization"`
	Postgres     postgres.PostgresConfig    `mapstructure:"postgres"`
	RabbitMQ     rabbitmq.RabbitMQConfig    `mapstructure:"rabbitmq"`
	S3           s3.S3Config                `mapstructure:"s3"`
	Log          logger.LoggerConfig        `mapstructure:"log"`
	JWT          jwt.JWTConfig              `mapstructure:"jwt"`
	CSRF         csrf.CSRFConfig            `mapstructure:"csrf"`
	CORS         middleware.CORSConfig      `mapstructure:"cors"`
	Validation   validator.ValidationConfig `mapstructure:"validation"`
	Sanitizer    sanitizer.SanitizerConfig  `mapstructure:"sanitizer"`
	Metrics      metrics.Config             `mapstructure:"metrics"`
}

type ServiceConfig struct {
	HTTP             httpserver.HTTPConfig   `mapstructure:"http"`
	GRPC             grpcserver.GRPCConfig   `mapstructure:"grpc"`
	ExpirationWorker expirationworker.Config `mapstructure:"expiration_worker"`
	OutboxWorker     outboxworker.Config     `mapstructure:"outbox_worker"`
}

func DefaultConfig() Config {
	httpCfg := httpserver.DefaultConfig()
	httpCfg.Port = "8082"

	metricsCfg := metrics.DefaultConfig()
	metricsCfg.Port = "9102"
	grpcCfg := grpcserver.DefaultConfig()
	grpcCfg.Port = "50053"

	return Config{
		Content: ServiceConfig{
			HTTP:             httpCfg,
			GRPC:             grpcCfg,
			ExpirationWorker: expirationworker.DefaultConfig(),
			OutboxWorker:     outboxworker.DefaultConfig(),
		},
		Identity:     identityclient.DefaultConfig(),
		Monetization: monetizationclient.DefaultConfig(),
		Postgres:     postgres.DefaultConfig(),
		RabbitMQ:     rabbitmq.DefaultConfig(),
		S3:           s3.DefaultConfig(),
		Log:          logger.DefaultConfig(),
		JWT:          jwt.DefaultConfig(),
		CSRF:         csrf.DefaultConfig(),
		CORS:         middleware.DefaultCORSConfig(),
		Validation:   validator.DefaultConfig(),
		Sanitizer:    sanitizer.DefaultConfig(),
		Metrics:      metricsCfg,
	}
}

func (c Config) Validate() error {
	return errors.Join(
		c.Content.HTTP.Validate(),
		c.Content.GRPC.Validate(),
		c.Content.ExpirationWorker.Validate(),
		c.Content.OutboxWorker.Validate(),
		c.Identity.Validate(),
		c.Monetization.Validate(),
		c.Postgres.Validate(),
		c.RabbitMQ.Validate(),
		c.S3.Validate(),
		c.Log.Validate(),
		c.JWT.Validate(),
		c.CSRF.Validate(),
		c.CORS.Validate(),
		c.Validation.Validate(),
		c.Sanitizer.Validate(),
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
		return nil, fmt.Errorf("validate content config: %w", err)
	}

	return &cfg, nil
}
