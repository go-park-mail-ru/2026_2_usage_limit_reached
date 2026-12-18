package payoutprovider

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigValidation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		edit    func(*Config)
		wantErr bool
	}{
		{name: "test gateway configured", edit: func(c *Config) {
			c.GatewayID = "test-gateway"
			c.SecretKey = "test-key"
		}},
		{
			name: "missing keys",
			edit: func(c *Config) {
				c.GatewayID = ""
				c.SecretKey = ""
			},
			wantErr: true,
		},
		{
			name: "invalid URL",
			edit: func(c *Config) {
				c.GatewayID = "test-gateway"
				c.SecretKey = "test-key"
				c.APIURL = "/relative"
			},
			wantErr: true,
		},
		{
			name: "invalid timeout",
			edit: func(c *Config) {
				c.GatewayID = "test-gateway"
				c.SecretKey = "test-key"
				c.Timeout = 0
			},
			wantErr: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := DefaultConfig()
			c.GatewayID = "test-gateway"
			c.SecretKey = "test-key"
			if tt.edit != nil {
				tt.edit(&c)
			}
			err := c.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
