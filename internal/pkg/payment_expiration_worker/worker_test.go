package paymentexpirationworker

import (
	"context"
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

	cfg.IterationTimeout = 0
	require.ErrorContains(t, cfg.Validate(), "iteration_timeout must be positive")
}

type deadlineWorker struct {
	cancel   context.CancelFunc
	deadline []bool
}

func (w *deadlineWorker) ReconcileProcessingAttempts(ctx context.Context, _ int) (int, error) {
	_, ok := ctx.Deadline()
	w.deadline = append(w.deadline, ok)
	w.cancel()
	return 0, nil
}

func (w *deadlineWorker) CancelExpiredOrders(ctx context.Context, _ int, _ time.Duration) (int, error) {
	_, ok := ctx.Deadline()
	w.deadline = append(w.deadline, ok)
	return 0, nil
}

func TestRunExpirationWorkerUsesDeadlinePerOperation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	worker := &deadlineWorker{cancel: cancel}
	cfg := DefaultConfig()
	cfg.Interval = time.Hour

	RunExpirationWorker(ctx, worker, cfg, nil)

	require.Equal(t, []bool{true, true}, worker.deadline)
}
