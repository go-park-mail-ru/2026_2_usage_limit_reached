package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

func query[T any](ctx context.Context, r *runner, q string, monitor bool, variables ...string) (T, error) {
	var b strings.Builder
	user := "perf"
	if monitor {
		user = "perf_monitor"
	}

	args := []string{"exec", "-T", "-e", "PGAPPNAME=perf-benchmark", "db", "psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-U", user, "-d", "ulr_perf"}
	err := r.compose(ctx, strings.NewReader(q), &b, append(args, variables...)...)
	return decode[T](b.String(), err)
}

func sqlFile[T any](ctx context.Context, r *runner, name string, variables ...string) (T, error) {
	b, err := os.ReadFile(r.path("sql", name))
	if err != nil {
		var zero T
		return zero, err
	}

	return query[T](ctx, r, string(b), name == "postgres-stats.sql", variables...)
}

type metricSeries struct {
	Metric map[string]string   `json:"metric"`
	Value  []json.RawMessage   `json:"value,omitempty"`
	Values [][]json.RawMessage `json:"values,omitempty"`
}

func (r *runner) queryPrometheus(ctx context.Context, kind string, p url.Values) ([]metricSeries, error) {
	var res struct {
		Status string `json:"status"`
		Data   struct {
			Result []metricSeries `json:"result"`
		} `json:"data"`
	}
	if err := r.get(ctx, prom+"/api/v1/"+kind+"?"+p.Encode(), &res); err != nil {
		return nil, err
	}

	if res.Status != "success" {
		return nil, fmt.Errorf("Prometheus query failed: %s", p.Get("query"))
	}

	return res.Data.Result, nil
}

func (r *runner) instant(ctx context.Context, q string) ([]metricSeries, error) {
	return r.queryPrometheus(ctx, "query", url.Values{"query": {q}})
}

func valueIsOne(s metricSeries) bool { return len(s.Value) == 2 && string(s.Value[1]) == `"1"` }

var monitoringJobs = []string{"identity", "content", "monetization", "notification", "node-exporter", "postgres", "prometheus"}

func hasLabels(rows []metricSeries, key string, wanted []string, keep func(metricSeries) bool) bool {
	seen := map[string]bool{}

	for _, r := range rows {
		if keep == nil || keep(r) {
			seen[r.Metric[key]] = true
		}
	}

	for _, v := range wanted {
		if !seen[v] {
			return false
		}
	}

	return true
}

type scrapeTarget struct {
	Labels    map[string]string `json:"labels"`
	Health    string            `json:"health"`
	LastError string            `json:"lastError"`
}

func targetProblems(targets []scrapeTarget) []string {
	seen := map[string]bool{}
	var problems []string
	for _, target := range targets {
		job := target.Labels["job"]
		seen[job] = true
		if target.Health != "up" {
			problems = append(problems, fmt.Sprintf("%s: %s (%s)", job, target.Health, target.LastError))
		}
	}
	for _, job := range monitoringJobs {
		if !seen[job] {
			problems = append(problems, job+": target not registered")
		}
	}
	return problems
}

func (r *runner) waitMonitoring(ctx context.Context) error {
	fmt.Println("Waiting for Prometheus targets")
	last := ""
	return retry(ctx, 90*time.Second, func(c context.Context) error {
		var res struct {
			Status string `json:"status"`
			Data   struct {
				Active []scrapeTarget `json:"activeTargets"`
			} `json:"data"`
		}
		if err := r.get(c, prom+"/api/v1/targets", &res); err != nil {
			return err
		}
		if res.Status != "success" {
			return fmt.Errorf("Prometheus targets request failed")
		}

		problems := targetProblems(res.Data.Active)
		if len(problems) > 0 {
			message := strings.Join(problems, "; ")
			if message != last {
				fmt.Println(message)
				last = message
			}
			return fmt.Errorf("monitoring targets not ready: %s", message)
		}

		pg, err := r.instant(c, "pg_up")
		if err != nil {
			return err
		}
		if len(pg) == 0 || !valueIsOne(pg[0]) {
			return fmt.Errorf("postgres-exporter reachable but pg_up is missing or zero")
		}

		for _, q := range []string{"node_cpu_seconds_total", "node_memory_MemAvailable_bytes", "node_disk_reads_completed_total"} {
			rows, err := r.instant(c, q)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return fmt.Errorf("node-exporter: missing %s", q)
			}
		}

		fmt.Println("Prometheus targets ready")
		return nil
	})
}

type metricTarget struct {
	Expr   string `json:"expr"`
	Legend string `json:"legendFormat"`
}
type metricPanel struct {
	ID      int            `json:"id"`
	Title   string         `json:"title"`
	Targets []metricTarget `json:"targets"`
}
type interval struct {
	Samples int      `json:"samples"`
	Mean    *float64 `json:"mean"`
	Max     *float64 `json:"max"`
}
type seriesStats struct {
	Labels map[string]string `json:"labels"`
	Before *float64          `json:"before"`
	After  *float64          `json:"after"`
	During interval          `json:"during"`
	Steps  []interval        `json:"steps"`
}
type sample struct{ time, value float64 }

func samples(rows [][]json.RawMessage) []sample {
	var v []sample

	for _, row := range rows {
		if len(row) != 2 {
			continue
		}

		var t float64
		var raw string
		if json.Unmarshal(row[0], &t) != nil || json.Unmarshal(row[1], &raw) != nil {
			continue
		}

		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			continue
		}

		v = append(v, sample{t, n})
	}

	return v
}

func summarize(s metricSeries, start, end float64, steps []loadtest.Summary) seriesStats {
	result := seriesStats{Labels: s.Metric, Steps: []interval{}}
	points := samples(s.Values)
	between := func(start, end float64) interval {
		var sum, max float64
		count := 0

		for _, p := range points {
			if p.time >= start && p.time <= end {
				if count == 0 || p.value > max {
					max = p.value
				}

				sum += p.value
				count++
			}
		}

		if count == 0 {
			return interval{}
		}

		mean := sum / float64(count)
		return interval{count, &mean, &max}
	}

	for _, p := range points {
		if p.time < start {
			v := p.value
			result.Before = &v
		}

		if p.time > end {
			v := p.value
			result.After = &v
		}
	}

	result.During = between(start, end)

	for _, step := range steps {
		result.Steps = append(result.Steps, between(step.Started, step.Ended))
	}

	return result
}

type measuredTarget struct {
	Query   string         `json:"query"`
	Legend  string         `json:"legend"`
	Series  []metricSeries `json:"series"`
	Summary []seriesStats  `json:"summary"`
}

func validateMeasured(panel int, series []metricSeries, stats []seriesStats) error {
	if len(series) == 0 {
		return fmt.Errorf("no series")
	}

	valid := false

	for _, s := range stats {
		if s.During.Samples > 0 {
			valid = true
		}
	}
	// I/O latency is undefined when there were no operations.
	if !valid && panel != 10 {
		return fmt.Errorf("no finite samples during load")
	}

	if panel == 4 || panel == 6 {
		for _, service := range services {
			ok := false

			for _, s := range stats {
				if s.Labels["service"] == service && s.During.Samples > 0 && s.Before != nil && s.After != nil {
					ok = true
					break
				}
			}

			if !ok {
				return fmt.Errorf("missing before/during/after samples: %s", service)
			}
		}
	}

	if panel == 3 || panel == 5 {
		ok := false

		for _, s := range stats {
			if s.Before != nil && s.After != nil && s.During.Samples > 0 {
				ok = true
			}
		}

		if !ok {
			return fmt.Errorf("missing host before/during/after samples")
		}
	}

	if panel == 14 {
		for _, s := range series {
			for _, p := range samples(s.Values) {
				if p.value != 1 {
					return fmt.Errorf("monitoring unavailable during interval: %v", s.Metric)
				}
			}
		}
	}

	return nil
}

func validateTarget(panel int, target metricTarget, series []metricSeries, stats []seriesStats, steps []loadtest.Summary) error {
	if err := validateMeasured(panel, series, stats); err != nil {
		return err
	}

	if panel == 1 || panel == 2 {
		if len(steps) == 0 {
			return fmt.Errorf("no HTTP steps")
		}

		method, path := "GET", "/feed"
		if steps[0].Unit == "posts" {
			method, path = "POST", "/posts"
		}

		found := false

		for _, s := range stats {
			if s.Labels["method"] == method && s.Labels["path"] == path && s.During.Samples > 0 {
				found = true
				break
			}
		}

		if !found {
			return fmt.Errorf("missing HTTP series for %s %s", method, path)
		}
	}

	if panel == 14 && strings.HasPrefix(target.Expr, "up{") {
		for _, job := range monitoringJobs {
			ok := false

			for _, s := range stats {
				if s.Labels["job"] == job && s.During.Samples > 0 {
					ok = true
					break
				}
			}

			if !ok {
				return fmt.Errorf("missing up samples for %s", job)
			}
		}
	}

	if panel != 10 {
		for i, step := range steps {
			if step.Ended-step.Started < 5 {
				continue
			}

			found := false

			for _, s := range stats {
				if i < len(s.Steps) && s.Steps[i].Samples > 0 {
					found = true
					break
				}
			}

			if !found {
				return fmt.Errorf("missing samples for step %d", i+1)
			}

			if panel == 4 || panel == 6 {
				for _, service := range services {
					ok := false

					for _, s := range stats {
						if s.Labels["service"] == service && i < len(s.Steps) && s.Steps[i].Samples > 0 {
							ok = true
							break
						}
					}

					if !ok {
						return fmt.Errorf("missing %s samples for step %d", service, i+1)
					}
				}
			}
		}
	}

	return nil
}

func (r *runner) exportMetrics(ctx context.Context, folder string, start, end, loadStart, loadEnd float64, steps []loadtest.Summary) error {
	contract, err := readJSON[[]metricPanel](r.path("monitoring", "metrics.json"))
	if err != nil {
		return err
	}

	var missing []string

	for _, panel := range contract {
		data := []measuredTarget{}

		for _, target := range panel.Targets {
			params := url.Values{
				"query": {target.Expr},
				"start": {strconv.FormatFloat(start, 'f', 6, 64)},
				"end":   {strconv.FormatFloat(end, 'f', 6, 64)},
				"step":  {"5s"},
			}

			v, err := r.queryPrometheus(ctx, "query_range", params)
			if err != nil {
				return err
			}

			t := measuredTarget{Query: target.Expr, Legend: target.Legend, Series: v, Summary: []seriesStats{}}

			for _, s := range v {
				t.Summary = append(t.Summary, summarize(s, loadStart, loadEnd, steps))
			}

			if err := validateTarget(panel.ID, target, v, t.Summary, steps); err != nil {
				missing = append(missing, fmt.Sprintf("panel %d: %s: %v", panel.ID, target.Legend, err))
			}

			data = append(data, t)
		}

		if err := writeJSON(filepath.Join(folder, fmt.Sprintf("metric-%02d.json", panel.ID)), map[string]any{"title": panel.Title, "targets": data}); err != nil {
			return err
		}
	}

	if len(missing) > 0 {
		if err := writeJSON(filepath.Join(folder, "missing-metrics.json"), missing); err != nil {
			return err
		}

		return fmt.Errorf("missing required metrics; see missing-metrics.json")
	}

	return nil
}

type row map[string]any
type snapshot struct {
	CapturedAt    string `json:"captured_at"`
	BlockSize     int    `json:"block_size"`
	Database      row    `json:"database"`
	StatementInfo row    `json:"statement_info"`
	Queries       []row  `json:"queries"`
	Tables        []row  `json:"tables"`
	Indexes       []row  `json:"indexes"`
}

func number(v any) float64 {
	if n, ok := v.(float64); ok {
		return n
	}

	return 0
}

func rowKey(r row, keys []string) string {
	v := make([]any, 0, len(keys))

	for _, k := range keys {
		v = append(v, r[k])
	}

	b, _ := json.Marshal(v)
	return string(b)
}

func deltaRows(before, after []row, keys, counters, gauges []string) ([]row, error) {
	old := map[string]row{}

	for _, r := range before {
		old[rowKey(r, keys)] = r
	}

	result := []row{}

	for _, r := range after {
		key := rowKey(r, keys)
		prev := old[key]
		out := row{}

		for _, k := range keys {
			out[k] = r[k]
		}

		for _, k := range counters {
			d := number(r[k]) - number(prev[k])
			if d < -1e-8 {
				return nil, fmt.Errorf("counter decreased: %s %s", key, k)
			}

			out[k] = d
		}

		for _, k := range gauges {
			out[k] = row{"before": number(prev[k]), "after": r[k]}
		}

		result = append(result, out)
	}

	return result, nil
}

func snapshotDelta(before, after snapshot) (row, error) {
	if !reflect.DeepEqual(before.StatementInfo, after.StatementInfo) || !reflect.DeepEqual(before.Database["stats_reset"], after.Database["stats_reset"]) {
		return nil, fmt.Errorf("PostgreSQL statistics reset or evicted")
	}

	queries, err := deltaRows(
		before.Queries, after.Queries,
		[]string{"userid", "queryid", "toplevel", "query"},
		[]string{
			"calls", "total_exec_time",
			"shared_blks_hit", "shared_blks_read",
			"shared_blks_dirtied", "shared_blks_written",
			"temp_blks_read", "temp_blks_written",
		},
		nil,
	)
	if err != nil {
		return nil, err
	}

	active := []row{}

	for _, q := range queries {
		if n := number(q["calls"]); n > 0 {
			q["mean_exec_time_ms"] = number(q["total_exec_time"]) / n
			active = append(active, q)
		}
	}

	sort.Slice(active, func(i, j int) bool {
		return number(active[i]["total_exec_time"]) > number(active[j]["total_exec_time"])
	})
	db, err := deltaRows(
		[]row{before.Database}, []row{after.Database}, nil,
		[]string{
			"xact_commit", "xact_rollback", "blks_hit", "blks_read",
			"temp_files", "temp_bytes", "deadlocks",
		},
		[]string{"size_bytes"},
	)
	if err != nil {
		return nil, err
	}

	tables, err := deltaRows(
		before.Tables, after.Tables,
		[]string{"schemaname", "relname"},
		[]string{"seq_scan", "idx_scan"},
		[]string{"table_bytes", "indexes_bytes"},
	)
	if err != nil {
		return nil, err
	}

	indexes, err := deltaRows(
		before.Indexes, after.Indexes,
		[]string{"schemaname", "relname", "indexrelname"},
		[]string{"idx_scan"},
		[]string{"size_bytes"},
	)
	if err != nil {
		return nil, err
	}

	return row{"database": db[0], "queries": active, "tables": tables, "indexes": indexes}, nil
}

func (r *runner) saveLogs(ctx context.Context, folder string, start, end float64) error {
	stamp := func(v float64) string { return time.Unix(0, int64(v*1e9)).UTC().Format(time.RFC3339Nano) }
	args := []string{"logs", "--no-color", "--timestamps", "--since", stamp(start), "--until", stamp(end)}

	for name, group := range map[string][]string{"services.log": services[:4], "db.log": {"db"}} {
		f, err := os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return err
		}

		err = r.compose(ctx, nil, f, append(append([]string{}, args...), group...)...)
		closeErr := f.Close()
		if err != nil {
			return err
		}

		if closeErr != nil {
			return closeErr
		}
	}

	f, err := os.Open(filepath.Join(folder, "db.log"))
	if err != nil {
		return err
	}

	defer f.Close()
	re := regexp.MustCompile(`\b([A-Z0-9]{5})\s+(ERROR|FATAL|PANIC):`)
	counts := map[string]int{}
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for s.Scan() {
		if m := re.FindStringSubmatch(s.Text()); m != nil {
			counts[m[2]+" "+m[1]]++
		}
	}

	if err = s.Err(); err != nil {
		return err
	}

	return writeJSON(filepath.Join(folder, "db-errors.json"), counts)
}
