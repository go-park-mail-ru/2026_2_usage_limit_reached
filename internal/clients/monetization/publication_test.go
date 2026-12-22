package monetizationclient

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/monetization/mock_clients_monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	pb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestResolvePublicationAudienceSkipsInvalidRecipients(t *testing.T) {
	for _, withMetric := range []bool{false, true} {
		t.Run(fmt.Sprintf("with_metric=%t", withMetric), func(t *testing.T) {
			id := uuid.New()
			counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_invalid_recipients_total", Help: "Invalid recipients."})
			var opts []Option
			if withMetric {
				opts = append(opts, WithInvalidRecipientsMetric(counter))
			}

			conn := mock_clients_monetization.NewMockClientConnInterface(t)
			stream := mock_clients_monetization.NewMockClientStream(t)
			conn.On("NewStream", mock.Anything, mock.Anything, pb.MonetizationService_ResolvePublicationAudience_FullMethodName, mock.Anything).Return(stream, nil).Once()
			stream.On("SendMsg", mock.Anything).Return(nil).Once()
			stream.On("CloseSend").Return(nil).Once()
			stream.On("RecvMsg", mock.Anything).Run(func(args mock.Arguments) {
				response := args.Get(0).(*pb.ResolvePublicationAudienceResponse)
				response.Recipients = []*pb.PublicationRecipient{nil, {RecipientId: "bad"}, {RecipientId: id.String(), Accessible: true}}
			}).Return(nil).Once()
			stream.On("RecvMsg", mock.Anything).Return(io.EOF).Once()
			client := New(conn, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)), opts...)
			var recipients []publication.AudienceRecipient
			err := client.ResolvePublicationAudience(t.Context(), publication.ResolvePublicationAudienceRequest{AuthorID: uuid.New(), PublishedAt: time.Now()}, func(batch []publication.AudienceRecipient) error {
				recipients = append(recipients, batch...)
				return nil
			})
			require.NoError(t, err)
			require.Equal(t, []publication.AudienceRecipient{{RecipientID: id, AccessibleAtPublication: true}}, recipients)
			if withMetric {
				require.Equal(t, float64(2), testutil.ToFloat64(counter))
			} else {
				require.Zero(t, testutil.ToFloat64(counter))
			}
		})
	}
}

func TestResolvePublicationAudienceStopsOnSaveError(t *testing.T) {
	conn := mock_clients_monetization.NewMockClientConnInterface(t)
	stream := mock_clients_monetization.NewMockClientStream(t)
	conn.On("NewStream", mock.Anything, mock.Anything, pb.MonetizationService_ResolvePublicationAudience_FullMethodName, mock.Anything).Return(stream, nil).Once()
	stream.On("SendMsg", mock.Anything).Return(nil).Once()
	stream.On("CloseSend").Return(nil).Once()

	for range 2 {
		id := uuid.New()
		stream.On("RecvMsg", mock.Anything).Run(func(args mock.Arguments) {
			args.Get(0).(*pb.ResolvePublicationAudienceResponse).Recipients = []*pb.PublicationRecipient{{RecipientId: id.String()}}
		}).Return(nil).Once()
	}

	client := New(conn, time.Minute, nil)
	wantErr := errors.New("save failed")
	calls := 0
	err := client.ResolvePublicationAudience(t.Context(), publication.ResolvePublicationAudienceRequest{AuthorID: uuid.New(), PublishedAt: time.Now()}, func(batch []publication.AudienceRecipient) error {
		calls++
		require.Len(t, batch, 1)
		if calls == 2 {
			return wantErr
		}
		return nil
	})
	require.ErrorIs(t, err, wantErr)
	require.Equal(t, 2, calls)
}
