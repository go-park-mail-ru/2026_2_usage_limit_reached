package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type RabbitMQConfig struct {
	Host             string `mapstructure:"host"`
	Port             int    `mapstructure:"port"`
	VHost            string `mapstructure:"vhost"`
	User             string `mapstructure:"user"`
	Password         string `mapstructure:"password"`
	TLS              bool   `mapstructure:"tls"`
	NotifyBufferSize int    `mapstructure:"notify_buffer_size"`
}

func DefaultConfig() RabbitMQConfig {
	return RabbitMQConfig{
		Host:             "rabbitmq",
		Port:             5672,
		VHost:            "/",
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
	conn   *amqp.Connection
	socket net.Conn
}

func NewClient(cfg RabbitMQConfig) (*Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return newClient(ctx, cfg)
}

func newClient(ctx context.Context, cfg RabbitMQConfig) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	var socket net.Conn
	var stop func() bool
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := amqp.DialConfig(cfg.DSN(), amqp.Config{
		Dial: func(network, address string) (net.Conn, error) {
			var err error
			socket, err = dialer.DialContext(ctx, network, address)
			if err == nil {
				stop = context.AfterFunc(ctx, func() { _ = socket.Close() })
			}
			return socket, err
		},
	})
	if stop != nil {
		stop()
	}
	if err != nil {
		if socket != nil {
			_ = socket.Close()
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("rabbitmq connection: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return &Client{conn: conn, socket: socket}, nil
}

func (c *Client) interruptOnCancel(ctx context.Context) func() bool {
	return context.AfterFunc(ctx, func() { _ = c.socket.Close() })
}

func (c *Client) abort() {
	_ = c.socket.Close()
}

func (c *Client) Close() error {
	return c.conn.CloseDeadline(time.Now().Add(3 * time.Second))
}
