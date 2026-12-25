package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type portBinding struct {
	HostIP    string `json:"host_ip"`
	Published string `json:"published"`
	Target    int    `json:"target"`
}
type serviceConfig struct {
	Ports       []portBinding     `json:"ports"`
	Environment map[string]string `json:"environment"`
}
type resourceConfig struct {
	Name     string `json:"name"`
	External bool   `json:"external"`
}
type composeConfig struct {
	Name     string                     `json:"name"`
	Services map[string]json.RawMessage `json:"services"`
	Volumes  map[string]resourceConfig  `json:"volumes"`
	Networks map[string]resourceConfig  `json:"networks"`
}
type portPair struct {
	Published string
	Target    int
}

var expectedPorts = map[string]portPair{
	"db":           {"15432", 5432},
	"identity":     {"18081", 8081},
	"content":      {"18082", 8082},
	"monetization": {"18083", 8083},
	"notification": {"18084", 8084},
	"seaweedfs":    {"18333", 8333},
	"prometheus":   {"19090", 9090},
	"grafana":      {"13001", 3000},
}

func validateConfig(c composeConfig) error {
	if c.Name != project {
		return fmt.Errorf("wrong Compose project: %s", c.Name)
	}

	for _, group := range []map[string]resourceConfig{c.Volumes, c.Networks} {
		for key, v := range group {
			if v.External || v.Name != project+"_"+key {
				return fmt.Errorf("non-test resource: %s", v.Name)
			}
		}
	}

	seen := map[string]bool{}

	for name, raw := range c.Services {
		var s serviceConfig
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}

		for _, p := range s.Ports {
			want, ok := expectedPorts[name]
			if !ok || seen[name] || p.HostIP != "127.0.0.1" || p.Published != want.Published || p.Target != want.Target {
				return fmt.Errorf("unexpected port for %s", name)
			}

			seen[name] = true
		}

		if name == "db" && (s.Environment["POSTGRES_USER"] != "perf" ||
			s.Environment["POSTGRES_DB"] != "ulr_perf" ||
			s.Environment["POSTGRES_PASSWORD"] != "perf-local-only") {
			return fmt.Errorf("wrong test database")
		}

		if name == "monetization" {
			if s.Environment["MONETIZATION_PROVIDERS_ACTIVE"] != "mock" {
				return fmt.Errorf("payment provider must be mock")
			}
			if s.Environment["MONETIZATION_PAYOUTS_GATEWAY_ID"] != "perf-test-only" ||
				s.Environment["MONETIZATION_PAYOUTS_SECRET_KEY"] != "perf-test-only" ||
				s.Environment["MONETIZATION_PAYOUTS_API_URL"] != "http://127.0.0.1:1/v3" {
				return fmt.Errorf("payouts must use isolated test settings")
			}
		}
	}

	if len(seen) != len(expectedPorts) {
		return fmt.Errorf("missing test ports")
	}

	return nil
}

func (r *runner) dedicated(ctx context.Context) error {
	out, err := r.output(ctx, "docker", "ps", "--format", `{{.Names}}|{{.Label "com.docker.compose.project"}}`)
	if err != nil {
		return err
	}

	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}

		name, p, _ := strings.Cut(line, "|")
		if p != project {
			return fmt.Errorf("foreign running container %s; use a dedicated VM", name)
		}
	}

	return nil
}

func (r *runner) owned(ctx context.Context, c composeConfig) (bool, error) {
	existing := false

	for _, entry := range []struct {
		kind  string
		group map[string]resourceConfig
	}{{"volume", c.Volumes}, {"network", c.Networks}} {
		kind, group := entry.kind, entry.group
		out, err := r.output(ctx, "docker", kind, "ls", "--format", "{{.Name}}")
		if err != nil {
			return false, err
		}

		known := map[string]bool{}

		for _, name := range strings.Fields(out) {
			known[name] = true
		}

		for _, res := range group {
			if !known[res.Name] {
				continue
			}

			v, err := decode[[]struct{ Labels map[string]string }](r.output(ctx, "docker", kind, "inspect", res.Name))
			if err != nil {
				return false, err
			}

			if len(v) != 1 || v[0].Labels["com.docker.compose.project"] != project {
				return false, fmt.Errorf("resource %s is not owned by %s", res.Name, project)
			}

			existing = true
		}
	}

	out, err := r.output(ctx, "docker", "ps", "-a", "--filter", "label=com.docker.compose.project="+project, "--format", `{{.Names}}|{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil {
		return false, err
	}

	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}

		name, dir, _ := strings.Cut(line, "|")
		if dir != r.root {
			return false, fmt.Errorf("container %s belongs to another checkout", name)
		}

		existing = true
	}

	return existing, nil
}

func (r *runner) inspect(ctx context.Context, dedicated bool) (composeConfig, bool, error) {
	var c composeConfig
	host, err := r.output(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return c, false, err
	}

	override := os.Getenv("DOCKER_HOST")
	if !strings.HasPrefix(host, "unix://") || (override != "" && !strings.HasPrefix(override, "unix://")) {
		return c, false, fmt.Errorf("local Linux Docker Engine required")
	}

	if err = r.exec(ctx, nil, nil, io.Discard, "docker", "info"); err != nil {
		return c, false, err
	}

	c, err = decode[composeConfig](r.coOutput(ctx, "config", "--format", "json"))
	if err != nil {
		return c, false, err
	}

	if err = validateConfig(c); err != nil {
		return c, false, err
	}

	if dedicated {
		if err = r.dedicated(ctx); err != nil {
			return c, false, err
		}
	}

	exists, err := r.owned(ctx, c)
	return c, exists, err
}

var versionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)(?:\.(\d+))?(?:[-+][\w.-]+)?$`)

func version(s string) ([3]int, error) {
	var v [3]int
	parts := versionPattern.FindStringSubmatch(s)
	if parts == nil {
		return v, fmt.Errorf("unknown version %q", s)
	}

	for i := range v {
		v[i], _ = strconv.Atoi(parts[i+1])
	}

	return v, nil
}

func atLeast(got, want string) error {
	a, e := version(got)
	if e != nil {
		return e
	}

	b, e := version(want)
	if e != nil {
		return e
	}

	for i := range a {
		if a[i] > b[i] {
			return nil
		}

		if a[i] < b[i] {
			return fmt.Errorf("require version >= %s, have %s", want, got)
		}
	}

	return nil
}

func (r *runner) preflight(ctx context.Context, o options, allowExisting bool) (composeConfig, bool, error) {
	var c composeConfig

	for _, tool := range []string{"docker", "go", "git", "uname", "free", "findmnt", o.Vegeta} {
		if _, err := exec.LookPath(tool); err != nil {
			return c, false, err
		}
	}

	c, exists, err := r.inspect(ctx, true)
	if err != nil {
		return c, false, err
	}

	compose, err := r.output(ctx, "docker", "compose", "version", "--short")
	if err != nil {
		return c, false, err
	}

	if err = atLeast(compose, "2.24.4"); err != nil {
		return c, false, err
	}

	if err = r.exec(ctx, nil, nil, io.Discard, o.Vegeta, "-version"); err != nil {
		return c, false, err
	}

	if exists && !o.Reset && !allowExisting {
		return c, false, fmt.Errorf("test stand already exists; use RESET=1 to delete only its volumes")
	}

	return c, exists, nil
}

func (r *runner) reset(ctx context.Context) error {
	if _, _, err := r.inspect(ctx, true); err != nil {
		return err
	}

	return r.co(ctx, "down", "--volumes", "--remove-orphans")
}

func (r *runner) stop(ctx context.Context) error {
	if _, _, err := r.inspect(ctx, false); err != nil {
		return err
	}

	return r.co(ctx, "stop")
}

func (r *runner) prepare(ctx context.Context) (retErr error) {
	if err := r.co(ctx, "config", "--quiet"); err != nil {
		return err
	}

	if err := r.co(ctx, "up", "-d", "--wait", "--wait-timeout", "180", "db"); err != nil {
		return err
	}

	if err := r.co(ctx, "run", "--rm", "--no-deps", "db_migrate"); err != nil {
		return err
	}

	ddl := r.path("init.sql")
	if _, err := os.Stat(ddl); os.IsNotExist(err) {
		count, err := query[int](ctx, r, "SELECT count(*) FROM post", false)
		if err != nil {
			return err
		}

		if count != 0 {
			return fmt.Errorf("cannot capture initial DDL from nonempty database")
		}

		f, err := os.CreateTemp(r.perf, "init.sql.*")
		if err != nil {
			return err
		}

		defer func() {
			if removeErr := os.Remove(f.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				retErr = errors.Join(retErr, removeErr)
			}
		}()
		err = r.compose(ctx, nil, f, "exec", "-T", "db", "pg_dump", "-U", "perf", "-d", "ulr_perf", "--schema-only", "--no-owner", "--no-acl")
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}

		if err = os.Rename(f.Name(), ddl); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	return r.compose(ctx, strings.NewReader(`CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='perf_monitor') THEN
 CREATE ROLE perf_monitor LOGIN PASSWORD 'perf-monitor-local';
 END IF;
END $$;
GRANT pg_monitor TO perf_monitor;
GRANT CONNECT ON DATABASE ulr_perf TO perf_monitor;`), os.Stdout, "exec", "-T", "db", "psql", "-U", "perf", "-d", "ulr_perf", "-v", "ON_ERROR_STOP=1")
}

func (r *runner) start(ctx context.Context) error {
	if _, _, err := r.inspect(ctx, true); err != nil {
		return err
	}

	if err := r.prepare(ctx); err != nil {
		return err
	}

	if err := r.prepareRabbitMQ(ctx); err != nil {
		return err
	}

	if err := r.co(ctx, "up", "-d", "--build", "--wait", "--wait-timeout", "240"); err != nil {
		return err
	}

	return r.waitReady(ctx)
}

type containerInfo struct {
	ID              string
	Image           string
	Config          struct{ Labels map[string]string }
	State           struct{ Running bool }
	NetworkSettings struct {
		Ports map[string][]struct{ HostIp, HostPort string }
	}
	HostConfig map[string]any
}

func (r *runner) containers(ctx context.Context, all bool, names ...string) ([]containerInfo, error) {
	args := []string{"ps", "-q"}
	if all {
		args = append(args, "-a")
	}

	args = append(args, names...)
	ids, err := r.coOutput(ctx, args...)
	if err != nil {
		return nil, err
	}

	if ids == "" {
		return nil, fmt.Errorf("test containers not found")
	}

	return decode[[]containerInfo](r.output(ctx, "docker", append([]string{"inspect", "--type", "container"}, strings.Fields(ids)...)...))
}

func (r *runner) runningPorts(ctx context.Context, names ...string) error {
	rows, err := r.containers(ctx, false, names...)
	if err != nil {
		return err
	}

	wanted := map[string]bool{}

	for _, name := range names {
		wanted[name] = true
	}

	for _, row := range rows {
		l := row.Config.Labels
		name := l["com.docker.compose.service"]
		if !wanted[name] || l["com.docker.compose.project"] != project || l["com.docker.compose.project.working_dir"] != r.root || !row.State.Running {
			return fmt.Errorf("unexpected running container %s", name)
		}

		p := expectedPorts[name]
		ports := row.NetworkSettings.Ports[strconv.Itoa(p.Target)+"/tcp"]
		if len(ports) != 1 || ports[0].HostIp != "127.0.0.1" || ports[0].HostPort != p.Published {
			return fmt.Errorf("incorrect running port: %s", name)
		}

		delete(wanted, name)
	}

	if len(wanted) != 0 {
		return fmt.Errorf("missing running services: %v", wanted)
	}

	return nil
}

func retry(ctx context.Context, timeout time.Duration, fn func(context.Context) error) error {
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		err := fn(wait)
		if err == nil {
			return nil
		}

		if sleep(wait, 3*time.Second) != nil {
			return err
		}
	}
}

func (r *runner) waitHTTP(ctx context.Context) error {
	return retry(ctx, 90*time.Second, func(c context.Context) error {
		if err := r.runningPorts(c, "identity", "content"); err != nil {
			return err
		}

		var csrf struct {
			Token string `json:"csrf_token"`
		}
		if err := r.get(c, identity+"/csrf", &csrf); err != nil {
			return err
		}

		if csrf.Token == "" {
			return fmt.Errorf("missing CSRF token")
		}

		var feed map[string]json.RawMessage
		if err := r.get(c, feedURL("feed"), &feed); err != nil {
			return err
		}

		var items []json.RawMessage
		if err := json.Unmarshal(feed["items"], &items); err != nil {
			return fmt.Errorf("invalid feed: %w", err)
		}

		return nil
	})
}

func (r *runner) waitReady(ctx context.Context) error {
	fmt.Println("Waiting for Identity and Content")
	if err := r.waitHTTP(ctx); err != nil {
		return err
	}

	if err := r.runningPorts(ctx, "prometheus"); err != nil {
		return err
	}

	if err := r.waitMonitoring(ctx); err != nil {
		return err
	}
	fmt.Println("Checking Docker Stats")
	source, err := r.dockerStatsSource(ctx)
	if err != nil {
		return err
	}
	defer source.client.CloseIdleConnections()
	if _, err = source.sample(ctx); err != nil {
		return fmt.Errorf("waiting for Docker Stats: %w", err)
	}
	return nil
}
