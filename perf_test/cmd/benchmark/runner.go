package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

const project = "ulr-perf"
const identity = "http://127.0.0.1:18081"
const content = "http://127.0.0.1:18082"
const prom = "http://127.0.0.1:19090"

var scenarios = []string{"feed", "common", "rare", "title"}
var terms = map[string]string{"feed": "", "common": "perffrequent", "rare": "perfrare", "title": "perftitle"}
var services = []string{"identity", "content", "monetization", "notification", "db"}
var writeJSON = loadtest.WriteJSON

type commandRunner func(ctx context.Context, env []string, input io.Reader, stdout io.Writer, name string, args ...string) error

type runner struct {
	root, perf string
	exec       commandRunner
	client     *http.Client
}

func newRunner(root string) *runner {
	r := &runner{
		root: root,
		perf: filepath.Join(root, "perf_test"),
		client: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{},
		},
	}
	r.exec = func(ctx context.Context, env []string, input io.Reader, stdout io.Writer, name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = root
		cmd.Env = env
		cmd.Stdin = input
		cmd.Stdout = stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}

		return nil
	}
	return r
}

func findRoot() (string, error) {
	p, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if _, err := os.Stat(filepath.Join(p, "perf_test", "test.env")); err == nil {
			return filepath.EvalSymlinks(p)
		}

		next := filepath.Dir(p)
		if next == p {
			return "", errors.New("run from ULR repository")
		}

		p = next
	}
}

func (r *runner) path(parts ...string) string {
	return filepath.Join(append([]string{r.perf}, parts...)...)
}

func (r *runner) run(ctx context.Context, name string, args ...string) error {
	return r.exec(ctx, nil, nil, os.Stdout, name, args...)
}

func (r *runner) output(ctx context.Context, name string, args ...string) (string, error) {
	var b bytes.Buffer
	err := r.exec(ctx, nil, nil, &b, name, args...)
	return strings.TrimSpace(b.String()), err
}

func composeEnv() []string {
	excluded := map[string]bool{
		"POSTGRES_USER":          true,
		"POSTGRES_PASSWORD":      true,
		"POSTGRES_DB":            true,
		"MIGRATE_DATABASE_URL":   true,
		"RABBITMQ_USER":          true,
		"RABBITMQ_PASSWORD":      true,
		"GRAFANA_ADMIN_USER":     true,
		"GRAFANA_ADMIN_PASSWORD": true,
	}
	var env []string

	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(key, "COMPOSE_") && !excluded[key] {
			env = append(env, v)
		}
	}

	return env
}

func (r *runner) compose(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	base := []string{"compose", "--project-name", project, "--env-file", "perf_test/test.env", "-f", "docker-compose.yaml", "-f", "perf_test/compose.yaml"}
	return r.exec(ctx, composeEnv(), in, out, "docker", append(base, args...)...)
}

func (r *runner) co(ctx context.Context, args ...string) error {
	return r.compose(ctx, nil, os.Stdout, args...)
}

func (r *runner) coOutput(ctx context.Context, args ...string) (string, error) {
	var b bytes.Buffer
	err := r.compose(ctx, nil, &b, args...)
	return strings.TrimSpace(b.String()), err
}

func decode[T any](s string, err error) (T, error) {
	var v T
	if err != nil {
		return v, err
	}

	err = json.Unmarshal([]byte(s), &v)
	return v, err
}

func readJSON[T any](path string) (T, error) {
	var v T
	b, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}

	return decode[T](string(b), nil)
}

func (r *runner) get(ctx context.Context, raw string, dst any) (err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return err
	}

	res, err := r.client.Do(req)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if res.StatusCode != 200 {
		return fmt.Errorf("GET %s: HTTP %d", raw, res.StatusCode)
	}

	return json.NewDecoder(res.Body).Decode(dst)
}

func feedURL(scenario string) string {
	q := url.Values{"sort": {"new"}, "limit": {"20"}}
	if terms[scenario] != "" {
		q.Set("q", terms[scenario])
	}

	return content + "/feed?" + q.Encode()
}

func positive(s string) (int, error) {
	if s == "" || strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, fmt.Errorf("invalid positive number %q", s)
	}

	n, e := strconv.Atoi(s)
	if e != nil || n < 1 {
		return 0, fmt.Errorf("invalid positive number %q", s)
	}

	return n, nil
}

func parseProfile(raw string, rate, amount int) ([]loadtest.Step, error) {
	if raw == "" {
		raw = fmt.Sprintf("%d:%d", rate, amount)
	}

	var steps []loadtest.Step

	for _, entry := range strings.Split(raw, ",") {
		a, b, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("profile format RPS:amount")
		}

		r, e := positive(a)
		if e != nil {
			return nil, e
		}

		n, e := positive(b)
		if e != nil {
			return nil, e
		}

		steps = append(steps, loadtest.Step{Rate: r, Amount: n})
	}

	return steps, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *runner) lock() (func(), error) {
	if err := os.MkdirAll(r.path("results"), 0700); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(r.path("results", ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}

	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("another benchmark or reset is running: %w", err), f.Close())
	}

	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}

func resultName(suffix string) string {
	return time.Now().UTC().Format("20060102T150405.000000Z") + "-" + suffix
}
