package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type brokerObject struct {
	Name  string `json:"name"`
	Vhost string `json:"vhost"`
}

type brokerBinding struct {
	Source          string `json:"source"`
	Destination     string `json:"destination"`
	DestinationType string `json:"destination_type"`
	RoutingKey      string `json:"routing_key"`
	Vhost           string `json:"vhost"`
}

type brokerDefinitions struct {
	Queues    []brokerObject  `json:"queues"`
	Exchanges []brokerObject  `json:"exchanges"`
	Bindings  []brokerBinding `json:"bindings"`
}

func missingObjects(wanted []brokerObject, output string) []string {
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			seen[fields[0]] = true
		}
	}

	var missing []string
	for _, item := range wanted {
		if item.Vhost == "/" && !seen[item.Name] {
			missing = append(missing, item.Name)
		}
	}
	return missing
}

func missingBindings(wanted []brokerBinding, output string) []string {
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 4 {
			seen[strings.Join(fields, "|")] = true
		}
	}

	var missing []string
	for _, item := range wanted {
		key := strings.Join([]string{item.Source, item.Destination, item.DestinationType, item.RoutingKey}, "|")
		if item.Vhost == "/" && !seen[key] {
			missing = append(missing, key)
		}
	}
	return missing
}

func (r *runner) rabbitOutput(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	return r.coOutput(ctx, append([]string{"exec", "-T", "rabbitmq", "rabbitmqctl", "-q"}, args...)...)
}

func (r *runner) checkRabbitTopology(ctx context.Context, defs brokerDefinitions) error {
	for _, group := range []struct {
		command string
		objects []brokerObject
	}{
		{"list_queues", defs.Queues},
		{"list_exchanges", defs.Exchanges},
	} {
		output, err := r.rabbitOutput(ctx, group.command, "-p", "/", "name")
		if err != nil {
			return fmt.Errorf("RabbitMQ %s: %w", group.command, err)
		}
		if missing := missingObjects(group.objects, output); len(missing) > 0 {
			return fmt.Errorf("RabbitMQ %s: missing %v", group.command, missing)
		}
	}

	output, err := r.rabbitOutput(ctx, "list_bindings", "-p", "/", "source_name", "destination_name", "destination_kind", "routing_key")
	if err != nil {
		return fmt.Errorf("RabbitMQ list_bindings: %w", err)
	}
	if missing := missingBindings(defs.Bindings, output); len(missing) > 0 {
		return fmt.Errorf("RabbitMQ missing bindings: %v", missing)
	}

	return nil
}

func (r *runner) prepareRabbitMQ(ctx context.Context) error {
	defs, err := readJSON[brokerDefinitions](filepath.Join(r.root, "deployments", "rabbitmq", "definitions.json"))
	if err != nil {
		return err
	}

	fmt.Println("Preparing RabbitMQ definitions")
	if err = r.co(ctx, "up", "-d", "--wait", "--wait-timeout", "120", "rabbitmq"); err != nil {
		return err
	}

	// Import after boot so a clean broker first creates its configured user.
	importCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	err = r.co(importCtx, "exec", "-T", "rabbitmq", "rabbitmqctl", "import_definitions", "/etc/rabbitmq/definitions.json")
	cancel()
	if err != nil {
		return fmt.Errorf("RabbitMQ definition import: %w", err)
	}

	last := ""
	if err = retry(ctx, 90*time.Second, func(c context.Context) error {
		err := r.checkRabbitTopology(c, defs)
		if err != nil && err.Error() != last {
			last = err.Error()
			fmt.Println(last)
		}
		return err
	}); err != nil {
		return fmt.Errorf("RabbitMQ definitions not ready: %w", err)
	}

	fmt.Println("RabbitMQ definitions ready")
	return nil
}
