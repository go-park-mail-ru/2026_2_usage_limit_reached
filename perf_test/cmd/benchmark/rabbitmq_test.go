package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRabbitTopology(t *testing.T) {
	t.Parallel()
	defs := brokerDefinitions{
		Queues:    []brokerObject{{Name: "notification.events", Vhost: "/"}},
		Exchanges: []brokerObject{{Name: "domain.events", Vhost: "/"}},
		Bindings:  []brokerBinding{{Source: "domain.events", Destination: "notification.events", DestinationType: "queue", RoutingKey: "content.post_published", Vhost: "/"}},
	}
	require.Empty(t, missingObjects(defs.Queues, "name\nnotification.events\n"))
	require.Equal(t, []string{"notification.events"}, missingObjects(defs.Queues, "name\n"))
	require.Empty(t, missingBindings(defs.Bindings, "source_name destination_name destination_kind routing_key\n\tnotification.events queue notification.events\ndomain.events\tnotification.events\tqueue\tcontent.post_published\n"))
	require.Len(t, missingBindings(defs.Bindings, "domain.events notification.events queue wrong.key"), 1)
}

func TestImportRabbitBeforeReadiness(t *testing.T) {
	t.Parallel()
	r, calls := fakeRunner(t, "", "Successfully started definition import", "name\nnotification.events", "name\ndomain.events", "source_name destination_name destination_kind routing_key\ndomain.events notification.events queue content.post_published")
	folder := filepath.Join(r.root, "deployments", "rabbitmq")
	require.NoError(t, os.MkdirAll(folder, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "definitions.json"), []byte(`{"queues":[{"name":"notification.events","vhost":"/"}],"exchanges":[{"name":"domain.events","vhost":"/"}],"bindings":[{"source":"domain.events","destination":"notification.events","destination_type":"queue","routing_key":"content.post_published","vhost":"/"}]}`), 0600))
	require.NoError(t, r.prepareRabbitMQ(t.Context()))
	require.Len(t, *calls, 5)
	require.Contains(t, (*calls)[0], "up -d --wait --wait-timeout 120 rabbitmq")
	require.Contains(t, (*calls)[1], "rabbitmqctl import_definitions /etc/rabbitmq/definitions.json")
	require.Contains(t, (*calls)[2], "list_queues")
	require.Contains(t, (*calls)[4], "list_bindings")
}
