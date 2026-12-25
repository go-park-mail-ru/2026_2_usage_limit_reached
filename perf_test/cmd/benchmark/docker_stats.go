package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

const statsInterval = 5 * time.Second

type cpuStats struct {
	CPUUsage struct {
		Total  uint64   `json:"total_usage"`
		PerCPU []uint64 `json:"percpu_usage"`
	} `json:"cpu_usage"`
	System uint64 `json:"system_cpu_usage"`
	Online uint64 `json:"online_cpus"`
}

type engineStats struct {
	CPU         cpuStats `json:"cpu_stats"`
	PreviousCPU cpuStats `json:"precpu_stats"`
	Memory      struct {
		Usage *uint64           `json:"usage"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

type containerSample struct {
	Timestamp   float64 `json:"timestamp"`
	Service     string  `json:"service"`
	CPUPercent  float64 `json:"cpu_percent"`
	MemoryBytes uint64  `json:"memory_bytes"`
}

func calculateStats(v engineStats) (float64, uint64, error) {
	online := v.CPU.Online
	if online == 0 {
		online = uint64(len(v.CPU.CPUUsage.PerCPU))
	}

	if online == 0 || v.PreviousCPU.System == 0 || v.CPU.System <= v.PreviousCPU.System ||
		v.CPU.CPUUsage.Total < v.PreviousCPU.CPUUsage.Total || v.Memory.Usage == nil {
		return 0, 0, fmt.Errorf("incomplete Docker CPU or memory counters")
	}

	cpuDelta := v.CPU.CPUUsage.Total - v.PreviousCPU.CPUUsage.Total
	systemDelta := v.CPU.System - v.PreviousCPU.System
	cpu := float64(cpuDelta) / float64(systemDelta) * float64(online) * 100

	memory := *v.Memory.Usage
	// Same cache adjustment as docker stats on Linux, for cgroup v1 and v2.
	cache, ok := v.Memory.Stats["total_inactive_file"]
	if !ok {
		cache = v.Memory.Stats["inactive_file"]
	}

	if cache < memory {
		memory -= cache
	}

	return cpu, memory, nil
}

type dockerStatsSource struct {
	client     *http.Client
	containers map[string]string
}

func (r *runner) dockerStatsSource(ctx context.Context) (*dockerStatsSource, error) {
	endpoint, err := r.output(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return nil, err
	}

	if override := os.Getenv("DOCKER_HOST"); override != "" && os.Getenv("DOCKER_CONTEXT") == "" {
		endpoint = override
	}
	if !strings.HasPrefix(endpoint, "unix://") {
		return nil, fmt.Errorf("cannot use Docker Stats without a local Unix socket")
	}

	socket := strings.TrimPrefix(endpoint, "unix://")
	if !filepath.IsAbs(socket) {
		return nil, fmt.Errorf("invalid Docker socket path")
	}

	rows, err := r.containers(ctx, false, services...)
	if err != nil {
		return nil, err
	}

	ids := make(map[string]string, len(services))
	for _, row := range rows {
		l := row.Config.Labels
		name := l["com.docker.compose.service"]
		if l["com.docker.compose.project"] != project || l["com.docker.compose.project.working_dir"] != r.root ||
			!row.State.Running || row.ID == "" || ids[name] != "" || !slices.Contains(services, name) {
			return nil, fmt.Errorf("unexpected container in Docker Stats: %s", name)
		}
		ids[name] = row.ID
	}

	for _, name := range services {
		if ids[name] == "" {
			return nil, fmt.Errorf("missing running test container: %s", name)
		}
	}

	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	return &dockerStatsSource{
		client:     &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		containers: ids,
	}, nil
}

func (s *dockerStatsSource) read(ctx context.Context, service, id string) (result containerSample, err error) {
	// stream=false gives both current and previous CPU stats.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+id+"/stats?stream=false", nil)
	if err != nil {
		return result, err
	}

	res, err := s.client.Do(req)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()

	if res.StatusCode != http.StatusOK {
		return result, fmt.Errorf("response from Docker Stats: HTTP %d for %s", res.StatusCode, service)
	}

	var v engineStats
	if err = json.NewDecoder(res.Body).Decode(&v); err != nil {
		return result, err
	}

	cpu, memory, err := calculateStats(v)
	if err != nil {
		return result, err
	}
	return containerSample{Timestamp: loadtest.Timestamp(time.Now()), Service: service, CPUPercent: cpu, MemoryBytes: memory}, nil
}

func (s *dockerStatsSource) sample(ctx context.Context) ([]containerSample, error) {
	type result struct {
		sample containerSample
		err    error
	}
	out := make(chan result, len(s.containers))
	for service, id := range s.containers {
		go func() {
			v, err := s.read(ctx, service, id)
			if err != nil {
				err = fmt.Errorf("%s: %w", service, err)
			}
			out <- result{v, err}
		}()
	}

	rows := make([]containerSample, 0, len(s.containers))
	var err error
	for range s.containers {
		item := <-out
		if item.err != nil {
			err = errors.Join(err, item.err)
			continue
		}
		rows = append(rows, item.sample)
	}

	return rows, err
}

type statsCollector struct {
	stop    context.CancelFunc
	done    chan struct{}
	samples []containerSample
	errors  []string
}

func startStatsCollector(ctx context.Context, source *dockerStatsSource) (*statsCollector, error) {
	first, err := source.sample(ctx)
	if err != nil {
		source.client.CloseIdleConnections()
		return nil, err
	}

	pollCtx, cancel := context.WithCancel(ctx)
	c := &statsCollector{stop: cancel, done: make(chan struct{}), samples: first}

	go func() {
		defer close(c.done)
		defer source.client.CloseIdleConnections()

		ticker := time.NewTicker(statsInterval)
		defer ticker.Stop()

		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				values, err := source.sample(pollCtx)
				if pollCtx.Err() != nil {
					return
				}
				c.samples = append(c.samples, values...)
				if err != nil {
					c.errors = append(c.errors, fmt.Sprintf("%s: %v", time.Now().UTC().Format(time.RFC3339), err))
				}
			}
		}
	}()

	return c, nil
}

func (c *statsCollector) finish() {
	c.stop()
	<-c.done
}

func statsSeries(rows []containerSample, memory bool) []metricSeries {
	byService := make(map[string][][]json.RawMessage)
	for _, s := range rows {
		value := strconv.FormatFloat(s.CPUPercent, 'g', -1, 64)
		if memory {
			value = strconv.FormatUint(s.MemoryBytes, 10)
		}
		ts := strconv.FormatFloat(s.Timestamp, 'f', 6, 64)
		byService[s.Service] = append(byService[s.Service], []json.RawMessage{json.RawMessage(ts), json.RawMessage(strconv.Quote(value))})
	}

	series := make([]metricSeries, 0, len(services))
	for _, service := range services {
		if points := byService[service]; len(points) > 0 {
			series = append(series, metricSeries{Metric: map[string]string{"service": service, "source": "docker-stats"}, Values: points})
		}
	}
	return series
}

func saveStatsCSV(folder string, rows []containerSample) (err error) {
	f, err := os.Create(filepath.Join(folder, "container-stats.csv"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	w := csv.NewWriter(f)
	if err = w.Write([]string{"timestamp", "service", "cpu_percent", "memory_bytes"}); err != nil {
		return err
	}

	for _, s := range rows {
		if err = w.Write([]string{strconv.FormatFloat(s.Timestamp, 'f', 6, 64), s.Service, strconv.FormatFloat(s.CPUPercent, 'g', -1, 64), strconv.FormatUint(s.MemoryBytes, 10)}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func (c *statsCollector) save(folder string, start, end, loadStart, loadEnd float64, steps []loadtest.Summary) error {
	rows := make([]containerSample, 0, len(c.samples))
	for _, s := range c.samples {
		if s.Timestamp >= start && s.Timestamp <= end {
			rows = append(rows, s)
		}
	}

	if err := saveStatsCSV(folder, rows); err != nil {
		return err
	}
	var problems []string
	for _, p := range []struct {
		id     int
		title  string
		memory bool
	}{
		{4, "CPU контейнеров (% одного ядра)", false},
		{6, "RAM контейнеров (working set)", true},
	} {
		series := statsSeries(rows, p.memory)
		summaries := make([]seriesStats, 0, len(series))
		for _, s := range series {
			summaries = append(summaries, summarize(s, loadStart, loadEnd, steps))
		}

		if err := writeJSON(filepath.Join(folder, fmt.Sprintf("metric-%02d.json", p.id)), map[string]any{
			"title":   p.title,
			"targets": []measuredTarget{{Query: "Docker Engine /containers/{id}/stats", Legend: "{{service}}", Series: series, Summary: summaries}},
		}); err != nil {
			return err
		}

		if err := validateMeasured(p.id, series, summaries); err != nil {
			problems = append(problems, fmt.Sprintf("metric %d: %v", p.id, err))
		}
		for i, step := range steps {
			if step.Ended-step.Started < 2*statsInterval.Seconds() {
				continue
			}
			for _, s := range summaries {
				if s.Steps[i].Samples == 0 {
					problems = append(problems, fmt.Sprintf("metric %d: missing %s samples in step %d", p.id, s.Labels["service"], i+1))
				}
			}
		}
	}

	problems = append(problems, c.errors...)
	if len(problems) > 0 {
		if err := writeJSON(filepath.Join(folder, "docker-stats-errors.json"), problems); err != nil {
			return err
		}
		return fmt.Errorf("incomplete Docker Stats; see docker-stats-errors.json")
	}
	return nil
}
