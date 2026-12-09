package paymentexpirationworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestConfigValidateRequiresPositiveProcessingTimeout(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ProcessingTimeout = 0

	require.ErrorContains(t, cfg.Validate(), "processing_timeout must be positive")

	cfg.ProcessingTimeout = time.Minute
	require.NoError(t, cfg.Validate())
}
