package monetizationclient

import (
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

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
			conn := NewMockClientConnInterface(t)
			conn.On("Invoke", mock.Anything, pb.MonetizationService_ResolvePublicationAudience_FullMethodName, mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					response := args.Get(3).(*pb.ResolvePublicationAudienceResponse)
					response.Recipients = []*pb.PublicationRecipient{nil, {RecipientId: "bad"}, {RecipientId: id.String(), Accessible: true}}
				}).Return(nil).Once()
			client := New(conn, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)), opts...)
			recipients, err := client.ResolvePublicationAudience(t.Context(), publication.ResolvePublicationAudienceRequest{AuthorID: uuid.New(), PublishedAt: time.Now()})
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
