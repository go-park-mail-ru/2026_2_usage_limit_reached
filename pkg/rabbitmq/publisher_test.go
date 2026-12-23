package rabbitmq

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"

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

func TestPublishDeadlineInterruptsBlockedSocketWrite(t *testing.T) {
	socket, peer := net.Pipe()
	defer func() { _ = socket.Close() }()
	defer func() { _ = peer.Close() }()
	require.NoError(t, socket.SetDeadline(time.Now().Add(10*time.Second)))
	require.NoError(t, peer.SetDeadline(time.Now().Add(10*time.Second)))

	// Complete the handshake, then keep the peer open without reading the publish.
	brokerReady := make(chan error, 1)
	go func() { brokerReady <- servePublisherHandshake(peer) }()
	conn, err := amqp.Open(socket, amqp.Config{Vhost: "/", SASL: []amqp.Authentication{&amqp.PlainAuth{Username: "guest", Password: "guest"}}})
	require.NoError(t, err)
	ch, err := conn.Channel()
	require.NoError(t, err)
	require.NoError(t, ch.Confirm(false))
	require.NoError(t, <-brokerReady)

	p := Publisher{client: &Client{conn: conn, socket: socket}, channel: ch}
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
	defer cancel()

	start := time.Now()
	err = p.Publish(ctx, messaging.PublishRequest{Key: "retry", Body: []byte("message")})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(start), 8*time.Second)
	require.NoError(t, ctx.Err())
}

func servePublisherHandshake(peer net.Conn) error {
	if _, err := io.CopyN(io.Discard, peer, 8); err != nil {
		return err
	}
	// Each method frame contains class ID, method ID and encoded arguments.
	for _, reply := range []struct {
		channel uint16
		method  []byte
	}{
		{0, []byte{0, 10, 0, 10, 0, 9, 0, 0, 0, 0, 0, 0, 0, 5, 'P', 'L', 'A', 'I', 'N', 0, 0, 0, 5, 'e', 'n', '_', 'U', 'S'}}, // connection.start
		{0, []byte{0, 10, 0, 30, 0, 0, 0, 2, 0, 0, 0, 0}},                                                                     // connection.tune
		{0, []byte{0, 10, 0, 41, 0}},          // connection.open-ok
		{1, []byte{0, 20, 0, 11, 0, 0, 0, 0}}, // channel.open-ok
		{1, []byte{0, 85, 0, 11}},             // confirm.select-ok
	} {
		frame := []byte{1}
		frame = binary.BigEndian.AppendUint16(frame, reply.channel)
		frame = binary.BigEndian.AppendUint32(frame, uint32(len(reply.method)))
		frame = append(frame, reply.method...)
		frame = append(frame, 0xce)
		if _, err := peer.Write(frame); err != nil {
			return err
		}
		if reply.method[1] == 85 {
			return nil
		}

		requests := 1
		if reply.method[3] == 30 {
			requests = 2 // connection.tune-ok and connection.open
		}
		for range requests {
			var header [7]byte
			if _, err := io.ReadFull(peer, header[:]); err != nil {
				return err
			}
			if _, err := io.CopyN(io.Discard, peer, int64(binary.BigEndian.Uint32(header[3:]))+1); err != nil {
				return err
			}
		}
	}
	return nil
}
