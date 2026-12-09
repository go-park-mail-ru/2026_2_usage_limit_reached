package postexpirationworker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deadlineRepo struct {
	cancel   context.CancelFunc
	deadline bool
}

func (r *deadlineRepo) DraftExpiredPosts(ctx context.Context, _ int) (int, error) {
	_, r.deadline = ctx.Deadline()
	r.cancel()
	return 0, nil
}

func TestRunExpirationWorkerUsesDeadlinePerBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &deadlineRepo{cancel: cancel}
	cfg := DefaultConfig()
	cfg.Interval = time.Hour

	runExpirationWorker(ctx, repo, nil, cfg)

	require.True(t, repo.deadline)
}
