package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/viper"

	amqpdelivery "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/amqp"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/stream"

	contentclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/content"
	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
)

const DefaultConfigPath = "configs/notification.yaml"

type Config struct {
	Notification ServiceConfig           `mapstructure:"notification"`
	Identity     identityclient.Config   `mapstructure:"identity"`
	Content      contentclient.Config    `mapstructure:"content"`
	Postgres     postgres.PostgresConfig `mapstructure:"postgres"`
	RabbitMQ     rabbitmq.RabbitMQConfig `mapstructure:"rabbitmq"`
	CSRF         csrf.CSRFConfig         `mapstructure:"csrf"`
	CORS         middleware.CORSConfig   `mapstructure:"cors"`
	Log          logger.LoggerConfig     `mapstructure:"log"`
	Metrics      metrics.Config          `mapstructure:"metrics"`
}

type ServiceConfig struct {
	HTTP     httpserver.HTTPConfig `mapstructure:"http"`
	Stream   stream.Config         `mapstructure:"stream"`
	Consumer amqpdelivery.Config   `mapstructure:"consumer"`
}

func DefaultConfig() Config {
	httpCfg := httpserver.DefaultConfig()
	httpCfg.Port = "8084"
	metricsCfg := metrics.DefaultConfig()
	metricsCfg.Port = "9104"
	return Config{
		Notification: ServiceConfig{HTTP: httpCfg, Stream: stream.DefaultConfig(), Consumer: amqpdelivery.DefaultConfig()},
		Identity:     identityclient.DefaultConfig(),
		Content:      contentclient.DefaultConfig(),
		Postgres:     postgres.DefaultConfig(),
		RabbitMQ:     rabbitmq.DefaultConfig(),
		CSRF:         csrf.DefaultConfig(),
		CORS:         middleware.DefaultCORSConfig(),
		Log:          logger.DefaultConfig(),
		Metrics:      metricsCfg,
	}
}

func (c Config) Validate() error {
	return errors.Join(
		c.Notification.Stream.Validate(),
		c.Notification.Consumer.Validate(),
		c.Notification.HTTP.Validate(),
		c.Identity.Validate(),
		c.Content.Validate(),
		c.Postgres.Validate(),
		c.RabbitMQ.Validate(),
		c.CSRF.Validate(),
		c.CORS.Validate(),
		c.Log.Validate(),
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
		return nil, fmt.Errorf("validate notification config: %w", err)
	}
	return &cfg, nil
}
