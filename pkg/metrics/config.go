package metrics

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Config struct {
	Port string `mapstructure:"port"`
	Path string `mapstructure:"path"`
}

func DefaultConfig() Config {
	return Config{
		Port: "9100",
		Path: "/metrics",
	}
}

func (c Config) Validate() error {
	var errs []error

	if port, err := strconv.Atoi(c.Port); err != nil || port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("metrics: port must be a number from 1 to 65535, got %q", c.Port))
	}

	if !strings.HasPrefix(c.Path, "/") {
		errs = append(errs, fmt.Errorf("metrics: path must start with '/', got %q", c.Path))
	}

	return errors.Join(errs...)
}
