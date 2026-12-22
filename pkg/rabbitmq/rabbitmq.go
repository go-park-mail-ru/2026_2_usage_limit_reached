package rabbitmq

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type RabbitMQConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	VHost    string `mapstructure:"vhost"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	TLS      bool   `mapstructure:"tls"`
	NotifyBufferSize int `mapstructure:"notify_buffer_size"`
}

func DefaultConfig() RabbitMQConfig {
	return RabbitMQConfig{
		Host:  "rabbitmq",
		Port:  5672,
		VHost: "/",
		NotifyBufferSize: 1,
	}
}

func (c RabbitMQConfig) Validate() error {
	var errs []error
	if c.Host == "" {
		errs = append(errs, errors.New("rabbitmq: host must not be empty"))
	}
	if c.Port < 1 || c.Port > 65535 {
		errs = append(errs, fmt.Errorf("rabbitmq: port must be between 1 and 65535, got %d", c.Port))
	}
	if c.VHost == "" {
		errs = append(errs, errors.New("rabbitmq: vhost must not be empty"))
	}
	if c.NotifyBufferSize < 1 {
		errs = append(errs, fmt.Errorf("rabbitmq: notify_buffer_size must be positive, got %d", c.NotifyBufferSize))
	}
	if c.User == "" {
		errs = append(errs, errors.New("rabbitmq: user must not be empty"))
	}
	if c.Password == "" {
		errs = append(errs, errors.New("rabbitmq: password must not be empty"))
	}
	return errors.Join(errs...)
}

func (c RabbitMQConfig) DSN() string {
	scheme := "amqp"
	if c.TLS {
		scheme = "amqps"
	}
	u := url.URL{
		Scheme:  scheme,
		Host:    net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		User:    url.UserPassword(c.User, c.Password),
		Path:    "/" + c.VHost,
		RawPath: "/" + url.PathEscape(c.VHost),
	}
	return u.String()
}

type Client struct {
	conn *amqp.Connection
}

func NewClient(cfg RabbitMQConfig) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	conn, err := amqp.DialConfig(cfg.DSN(), amqp.Config{
		Dial: amqp.DefaultDial(3 * time.Second),
	})

	if err != nil {
		return nil, fmt.Errorf("rabbitmq connection: %w", err)
	}
	return &Client{conn: conn}, nil
}

func (c *Client) Close() error {
	return c.conn.CloseDeadline(time.Now().Add(3 * time.Second))
}
