package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/stretchr/testify/require"
)

func defaults(t *testing.T) options {
	t.Helper()
	o, err := flags("benchmark", nil)
	require.NoError(t, err)
	o.Posts = 103
	o.Rate = 20
	o.Seconds = 30
	return o
}

func TestProfiles(t *testing.T) {
	t.Parallel()
	o := defaults(t)
	p, err := profiles(o)
	require.NoError(t, err)
	require.Equal(t, "20:103", profileString(p[0].Write))
	require.Equal(t, "10:26,20:26,40:26,80:25", profileString(p[1].Write))
	require.Equal(t, "10:30,20:30,40:30,80:30", profileString(p[1].Read))
	o.WriteProfile = "10:50,20:49"
	_, err = profiles(o)
	require.Error(t, err)
}

func configFixture(t *testing.T) composeConfig {
	t.Helper()
	c := composeConfig{Name: project, Volumes: map[string]resourceConfig{"pgdata": {Name: project + "_pgdata"}}, Networks: map[string]resourceConfig{"default": {Name: project + "_default"}}, Services: map[string]json.RawMessage{}}

	for name, p := range expectedPorts {
		s := serviceConfig{Ports: []portBinding{{HostIP: "127.0.0.1", Published: p.Published, Target: p.Target}}}
		if name == "db" {
			s.Environment = map[string]string{"POSTGRES_USER": "perf", "POSTGRES_DB": "ulr_perf", "POSTGRES_PASSWORD": "perf-local-only"}
		}

		if name == "monetization" {
			s.Environment = map[string]string{"MONETIZATION_PROVIDERS_ACTIVE": "mock", "MONETIZATION_PAYOUTS_GATEWAY_ID": "perf-test-only", "MONETIZATION_PAYOUTS_SECRET_KEY": "perf-test-only", "MONETIZATION_PAYOUTS_API_URL": "http://127.0.0.1:1/v3"}
		}

		b, err := json.Marshal(s)
		require.NoError(t, err)
		c.Services[name] = b
	}

	return c
}

func TestConfig(t *testing.T) {
	t.Parallel()
	c := configFixture(t)
	require.NoError(t, validateConfig(c))
	c.Volumes["pgdata"] = resourceConfig{Name: "posty_pgdata"}
	require.Error(t, validateConfig(c))
	c = configFixture(t)
	c.Networks["default"] = resourceConfig{Name: project + "_default", External: true}
	require.Error(t, validateConfig(c))
	c = configFixture(t)
	c.Services["db"] = json.RawMessage(`{"ports":[{"host_ip":"0.0.0.0","published":"15432","target":5432}]}`)
	require.Error(t, validateConfig(c))
}

func fakeRunner(t *testing.T, outputs ...string) (*runner, *[]string) {
	t.Helper()
	r := newRunner(t.TempDir())
	calls := []string{}
	i := 0
	r.exec = func(_ context.Context, _ []string, _ io.Reader, out io.Writer, name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if i >= len(outputs) {
			return fmt.Errorf("unexpected command: %s", calls[len(calls)-1])
		}

		s := outputs[i]
		i++
		if out != nil {
			_, _ = io.WriteString(out, s)
		}

		return nil
	}
	return r, &calls
}

func TestForeignContainers(t *testing.T) {
	t.Parallel()
	r, _ := fakeRunner(t, "posty-content|posty")
	require.Error(t, r.dedicated(t.Context()))
	r, _ = fakeRunner(t, "a|ulr-perf")
	require.NoError(t, r.dedicated(t.Context()))
}

func TestRemoteDockerRejected(t *testing.T) {
	r, calls := fakeRunner(t, "ssh://host")
	require.Error(t, r.reset(t.Context()))
	require.Len(t, *calls, 1)
}

func TestForeignVolume(t *testing.T) {
	t.Parallel()
	r, _ := fakeRunner(t, "ulr-perf_pgdata", `[{"Labels":{"com.docker.compose.project":"posty"}}]`)
	c := composeConfig{Volumes: map[string]resourceConfig{"pgdata": {Name: project + "_pgdata"}}}
	_, err := r.owned(t.Context(), c)
	require.Error(t, err)
}

func TestForeignCheckout(t *testing.T) {
	t.Parallel()
	r, _ := fakeRunner(t, "", "", "db|/other/path")
	_, err := r.owned(t.Context(), composeConfig{})
	require.Error(t, err)
}

func TestWrongPort(t *testing.T) {
	t.Parallel()
	r, calls := fakeRunner(t, "id")
	item := containerInfo{}
	item.Config.Labels = map[string]string{"com.docker.compose.project": project, "com.docker.compose.project.working_dir": r.root, "com.docker.compose.service": "identity"}
	item.State.Running = true
	b, err := json.Marshal([]containerInfo{item})
	require.NoError(t, err)
	r.exec = func(_ context.Context, _ []string, _ io.Reader, out io.Writer, name string, args ...string) error {
		*calls = append(*calls, name)
		if len(*calls) == 1 {
			_, _ = io.WriteString(out, "id")
		} else {
			_, _ = out.Write(b)
		}

		return nil
	}
	require.Error(t, r.runningPorts(t.Context(), "identity"))
}

func TestVersions(t *testing.T) {
	t.Parallel()
	require.NoError(t, atLeast("v2.24.4-desktop.1", "2.24.4"))
	require.Error(t, atLeast("2.24.3", "2.24.4"))
	require.Error(t, atLeast("unknown", "2.24.4"))
}

func TestLock(t *testing.T) {
	t.Parallel()
	r := newRunner(t.TempDir())
	release, err := r.lock()
	require.NoError(t, err)
	_, err = r.lock()
	require.Error(t, err)
	release()
	release2, err := r.lock()
	require.NoError(t, err)
	release2()
}

type fakeSuite struct {
	calls []string
	fail  bool
}

func (f *fakeSuite) reset(context.Context) error { f.calls = append(f.calls, "reset"); return nil }

func (f *fakeSuite) start(context.Context) error { f.calls = append(f.calls, "start"); return nil }

func (f *fakeSuite) captureRuntimeEnvironment(context.Context, string) (runtimeEnvironment, error) {
	return runtimeEnvironment{}, nil
}

func (f *fakeSuite) dedicated(context.Context) error { return nil }

func (f *fakeSuite) benchmark(_ context.Context, _ options, scenario, raw, folder string) ([]loadtest.Summary, error) {
	f.calls = append(f.calls, scenario)
	s := []loadtest.Summary{{ActualRPS: 20, Successful: 100}}
	if f.fail {
		return s, errors.New("POST failed")
	}

	return s, nil
}

func (f *fakeSuite) stop(context.Context) error { f.calls = append(f.calls, "stop"); return nil }

func (f *fakeSuite) saveStartup(context.Context, string) {}

func TestSuiteOrder(t *testing.T) {
	t.Parallel()
	o := defaults(t)
	plan, err := profiles(o)
	require.NoError(t, err)
	folder := t.TempDir()
	f := &fakeSuite{}
	require.NoError(t, runSuite(t.Context(), f, o, plan, false, environment{Runtime: map[string]runtimeEnvironment{}}, nil, folder))
	require.Equal(t, []string{"start", "write", "feed", "common", "rare", "title", "reset", "start", "write", "feed", "common", "rare", "title", "stop"}, f.calls)
	state, err := readJSON[suiteState](filepath.Join(folder, "suite.json"))
	require.NoError(t, err)
	require.Equal(t, "passed", state.Status)
	require.Len(t, state.Runs, 10)
}

func TestFailedSuitePreservesResults(t *testing.T) {
	t.Parallel()
	o := defaults(t)
	plan, err := profiles(o)
	require.NoError(t, err)
	folder := t.TempDir()
	f := &fakeSuite{fail: true}
	require.ErrorContains(t, runSuite(t.Context(), f, o, plan, false, environment{Runtime: map[string]runtimeEnvironment{}}, nil, folder), "POST failed")
	require.Equal(t, []string{"start", "write"}, f.calls)
	state, err := readJSON[suiteState](filepath.Join(folder, "suite.json"))
	require.NoError(t, err)
	require.Equal(t, "failed", state.Status)
	require.Equal(t, "failed", state.Runs[0].Status)
	b, err := os.ReadFile(filepath.Join(folder, "summary.csv"))
	require.NoError(t, err)
	require.Contains(t, string(b), "static,write")
}

func TestMismatchBeforeReset(t *testing.T) {
	t.Parallel()
	o := defaults(t)
	plan, err := profiles(o)
	require.NoError(t, err)
	f := &fakeSuite{}
	a, b := environment{Host: row{"cpu": 4}}, environment{Host: row{"cpu": 8}}
	require.Error(t, runSuite(t.Context(), f, o, plan, true, b, &a, t.TempDir()))
	require.Empty(t, f.calls)
}

func TestRetainStand(t *testing.T) {
	t.Parallel()
	o := defaults(t)
	o.Mode = "static"
	o.KeepRunning = true
	plan, err := profiles(o)
	require.NoError(t, err)
	f := &fakeSuite{}
	require.NoError(t, runSuite(t.Context(), f, o, plan, false, environment{Runtime: map[string]runtimeEnvironment{}}, nil, t.TempDir()))
	require.NotContains(t, f.calls, "stop")
}

func TestDoctorReadOnly(t *testing.T) {
	o := defaults(t)
	// LookPath needs local executables; the command runner itself is a stub.
	tools := t.TempDir()

	for _, name := range []string{"docker", "vegeta", "go", "git", "uname", "free", "findmnt"} {
		require.NoError(t, os.WriteFile(filepath.Join(tools, name), nil, 0700))
	}

	t.Setenv("PATH", tools)
	t.Setenv("DOCKER_HOST", "")
	c, err := json.Marshal(configFixture(t))
	require.NoError(t, err)

	for _, existing := range []bool{false, true} {
		volume, inspect := "", ""
		outputs := []string{"unix:///var/run/docker.sock", "", string(c), "", volume}
		if existing {
			outputs[4] = "ulr-perf_pgdata"
			inspect = `[{"Labels":{"com.docker.compose.project":"ulr-perf"}}]`
			outputs = append(outputs, inspect)
		}

		outputs = append(outputs, "", "", "2.24.4", "")
		r, calls := fakeRunner(t, outputs...)
		require.NoError(t, os.WriteFile(filepath.Join(r.root, "go.mod"), []byte("module x\ngo 1.26.4\n"), 0600))
		o.Reset = existing
		require.NoError(t, r.doctor(t.Context(), o))

		for _, cmd := range *calls {
			require.NotContains(t, cmd, " down ")
			require.NotContains(t, cmd, " up ")
			require.NotContains(t, cmd, " stop")
		}

		_, err = os.Stat(r.path("results"))
		require.True(t, os.IsNotExist(err))
		if existing {
			r, _ = fakeRunner(t, outputs...)
			require.NoError(t, os.WriteFile(filepath.Join(r.root, "go.mod"), []byte("module x\ngo 1.26.4\n"), 0600))
			o.Reset = false
			_, _, err = r.preflight(t.Context(), o, false)
			require.ErrorContains(t, err, "RESET=1")
		}
	}
}
