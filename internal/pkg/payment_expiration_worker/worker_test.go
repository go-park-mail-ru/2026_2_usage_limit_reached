package paymentexpirationworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestConfigValidateRequiresPositiveProcessingAttemptTimeout(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ProcessingAttemptTimeout = 0

	require.ErrorContains(t, cfg.Validate(), "processing_attempt_timeout must be positive")

	cfg.ProcessingAttemptTimeout = time.Minute
	require.NoError(t, cfg.Validate())
}
