package rabbitmq

import (
	"context"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/require"
)

func TestWaitConfirm(t *testing.T) {
	confirms := make(chan amqp.Confirmation, 1)
	returns := make(chan amqp.Return, 1)
	p := Publisher{confirms: confirms, returns: returns}

	returns <- amqp.Return{ReplyText: "NO_ROUTE"}

	confirms <- amqp.Confirmation{Ack: true}

	require.ErrorContains(t, p.waitConfirm(t.Context()), "NO_ROUTE")

	confirms <- amqp.Confirmation{Ack: true}

	require.NoError(t, p.waitConfirm(t.Context()))

	confirms <- amqp.Confirmation{Ack: false}

	require.Error(t, p.waitConfirm(t.Context()))

	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()

	require.ErrorIs(t, p.waitConfirm(ctx), context.DeadlineExceeded)

	close(confirms)
	require.ErrorIs(t, p.waitConfirm(t.Context()), amqp.ErrClosed)
}
