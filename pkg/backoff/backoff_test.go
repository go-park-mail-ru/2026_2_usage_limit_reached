package backoff

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExponential(t *testing.T) {
	for _, tc := range []struct {
		failures int
		want     time.Duration
	}{
		{0, 10 * time.Second}, {1, 20 * time.Second}, {2, 40 * time.Second},
		{5, 320 * time.Second}, {6, 10 * time.Minute}, {1000000, 10 * time.Minute},
	} {
		require.Equal(t, tc.want, Exponential(tc.failures, 10*time.Second, 10*time.Minute))
	}
	require.Equal(t, time.Minute, Exponential(6, time.Second, time.Minute))
}
