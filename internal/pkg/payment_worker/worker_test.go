package paymentworker

import (
	"context"
	"errors"
	"io"
	"log/slog"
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

type testPaymentWorker struct {
	calls  []string
	cancel context.CancelFunc
	fail   bool
}

func (w *testPaymentWorker) ReconcileProcessingOrders(context.Context, int) (int, error) {
	w.calls = append(w.calls, "reconcile")
	if w.fail {
		return 0, errors.New("provider unavailable")
	}
	return 0, nil
}
func (w *testPaymentWorker) RenewSubscriptions(context.Context, int) (int, error) {
	w.calls = append(w.calls, "renew")
	if w.fail {
		return 0, errors.New("renewal unavailable")
	}
	return 1, nil
}
func (w *testPaymentWorker) ProcessAuthorPayouts(context.Context, int) (int, error) {
	w.calls = append(w.calls, "payout")
	if w.fail {
		return 0, errors.New("payout gateway unavailable")
	}
	return 1, nil
}

func (w *testPaymentWorker) ProcessRefunds(context.Context, int) (int, error) {
	w.calls = append(w.calls, "refund")
	if w.fail {
		return 0, errors.New("refund API unavailable")
	}
	return 1, nil
}

func (w *testPaymentWorker) CancelExpiredOrders(context.Context, int, time.Duration) (int, error) {
	w.calls = append(w.calls, "cancel")
	w.cancel()
	return 0, nil
}

func TestWorkerReconcilesAndRenews(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "successful iteration", true: "independent failures"}[fail], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			worker := &testPaymentWorker{cancel: cancel, fail: fail}
			cfg := DefaultConfig()
			cfg.Interval = time.Hour
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			RunPaymentWorker(ctx, worker, cfg, logger)
			require.Equal(t, []string{"reconcile", "renew", "refund", "payout", "cancel"}, worker.calls)
		})
	}
}
