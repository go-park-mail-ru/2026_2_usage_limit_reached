package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/stretchr/testify/require"
)

const sampleStatsJSON = `{
 "cpu_stats":{"cpu_usage":{"total_usage":300},"system_cpu_usage":3000,"online_cpus":4},
 "precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":1000},
 "memory_stats":{"usage":1000,"stats":{"inactive_file":250}}
}`

func TestDockerStatsCalculation(t *testing.T) {
	t.Parallel()
	var v engineStats
	require.NoError(t, json.Unmarshal([]byte(sampleStatsJSON), &v))
	cpu, memory, err := calculateStats(v)
	require.NoError(t, err)
	require.InDelta(t, 40, cpu, 0.0001)
	require.Equal(t, uint64(750), memory)

	v.Memory.Stats = map[string]uint64{"total_inactive_file": 400}
	_, memory, err = calculateStats(v)
	require.NoError(t, err)
	require.Equal(t, uint64(600), memory)

	v.CPU.CPUUsage.Total = v.PreviousCPU.CPUUsage.Total
	cpu, _, err = calculateStats(v)
	require.NoError(t, err)
	require.Zero(t, cpu)

	v.PreviousCPU.System = 0
	_, _, err = calculateStats(v)
	require.Error(t, err)
}

func TestDockerStatsUnixSocket(t *testing.T) {
	// Unix paths are limited in length, so use a short temp directory.
	dir, err := os.MkdirTemp("/tmp", "ulr-stats-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "docker.sock")
	listener, err := net.Listen("unix", socket)
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skip("Unix sockets unavailable in test sandbox")
	}
	require.NoError(t, err)

	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasPrefix(req.URL.Path, "/containers/") || !strings.HasSuffix(req.URL.Path, "/stats") || req.URL.Query().Get("stream") != "false" {
			http.Error(w, "bad request", 400)
			return
		}
		_, _ = w.Write([]byte(sampleStatsJSON))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_CONTEXT", "")
	r := newRunner(t.TempDir())
	containers := []containerInfo{}
	var ids []string
	for _, service := range services {
		c := containerInfo{ID: "test-" + service}
		c.State.Running = true
		c.Config.Labels = map[string]string{
			"com.docker.compose.project":             project,
			"com.docker.compose.project.working_dir": r.root,
			"com.docker.compose.service":             service,
		}
		containers = append(containers, c)
		ids = append(ids, c.ID)
	}
	data, err := json.Marshal(containers)
	require.NoError(t, err)
	fake, _ := fakeRunner(t, "unix://"+socket, strings.Join(ids, "\n"), string(data))
	r.exec = fake.exec

	source, err := r.dockerStatsSource(t.Context())
	require.NoError(t, err)
	defer source.client.CloseIdleConnections()

	rows, err := source.sample(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, len(services))
	for _, row := range rows {
		require.Equal(t, uint64(750), row.MemoryBytes)
		require.InDelta(t, 40, row.CPUPercent, 0.0001)
	}
}

func TestDockerStatsResultFiles(t *testing.T) {
	t.Parallel()
	c := statsCollector{}
	for _, name := range services {
		for _, at := range []float64{5, 15, 20, 25} {
			c.samples = append(c.samples, containerSample{Timestamp: at, Service: name, MemoryBytes: 10, CPUPercent: 20})
		}
	}
	folder := t.TempDir()
	steps := []loadtest.Summary{{Started: 10, Ended: 20}}
	require.NoError(t, c.save(folder, 0, 30, 10, 20, steps))
	require.FileExists(t, filepath.Join(folder, "container-stats.csv"))
	require.FileExists(t, filepath.Join(folder, "metric-04.json"))
	require.FileExists(t, filepath.Join(folder, "metric-06.json"))

	c.samples = c.samples[:4]
	require.Error(t, c.save(t.TempDir(), 0, 30, 10, 20, steps))
}

func TestPrometheusTargetDiagnostics(t *testing.T) {
	t.Parallel()
	rows := []scrapeTarget{}
	for _, job := range monitoringJobs {
		rows = append(rows, scrapeTarget{Labels: map[string]string{"job": job}, Health: "up"})
	}
	require.Empty(t, targetProblems(rows))
	rows[2].Health = "down"
	rows[2].LastError = "connection refused"
	problems := targetProblems(rows[:len(rows)-1])
	require.Contains(t, problems, fmt.Sprintf("%s: down (connection refused)", monitoringJobs[2]))
	require.Contains(t, problems, monitoringJobs[len(monitoringJobs)-1]+": target not registered")
}

func TestDockerStatsHTTPRequests(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || !strings.HasSuffix(req.URL.Path, "/stats") || req.URL.Query().Get("stream") != "false" {
			http.Error(w, "bad request", 400)
			return
		}
		_, _ = w.Write([]byte(sampleStatsJSON))
	}))
	defer server.Close()

	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	source := &dockerStatsSource{client: &http.Client{Transport: transport}, containers: map[string]string{"db": "test-db", "content": "test-content"}}
	defer source.client.CloseIdleConnections()
	rows, err := source.sample(t.Context())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Equal(t, uint64(750), row.MemoryBytes)
		require.InDelta(t, 40, row.CPUPercent, 0.0001)
	}
}
