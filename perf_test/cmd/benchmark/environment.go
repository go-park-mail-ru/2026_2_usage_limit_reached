package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

const environmentVersion = 1

var apps = []string{"identity", "content", "monetization", "notification"}
var harness = []string{
	"monitoring/metrics.json",
	"monitoring/prometheus.yml",
	"sql/postgres-stats.sql",
	"sql/verify-posts.sql",
	"cmd/generate/main.go",
	"cmd/generate/posts.go",
	"cmd/generate/authors.go",
	"test.env",
	"init.sql",
	"Makefile",
	"internal/loadtest/vegeta.go",
}

func sha(path string) (_ string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer func() { err = errors.Join(err, f.Close()) }()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashText(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func normalize(v any) (row, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	return decode[row](string(b), nil)
}

type environment struct {
	Version           int                           `json:"version"`
	Workload          row                           `json:"workload"`
	Host              row                           `json:"host"`
	Tools             row                           `json:"tools"`
	Limits            row                           `json:"limits"`
	Harness           map[string]string             `json:"harness"`
	ApplicationConfig map[string]string             `json:"application_config"`
	Source            row                           `json:"source"`
	Runtime           map[string]runtimeEnvironment `json:"runtime"`
}
type runtimeEnvironment struct {
	InfrastructureImages map[string]string `json:"infrastructure_images"`
	ApplicationImages    map[string]string `json:"application_images"`
	Limits               row               `json:"limits"`
	PostgresSettings     row               `json:"postgres_settings"`
	SchemaSHA256         string            `json:"schema_sha256"`
}

func workload(o options, plan []profile) (row, error) {
	p := map[string]any{}

	for _, v := range plan {
		p[v.Mode] = row{"write": stepPairs(v.Write), "read": stepPairs(v.Read)}
	}

	return normalize(row{
		"posts":          o.Posts,
		"authors":        o.Authors,
		"seed":           o.Seed,
		"settle":         o.Settle,
		"max_workers":    o.MaxWorkers,
		"scenario_order": append([]string{"write"}, scenarios...),
		"profiles":       p,
	})
}

func stepPairs(steps []loadtest.Step) [][]int {
	v := [][]int{}

	for _, p := range steps {
		v = append(v, []int{p.Rate, p.Amount})
	}

	return v
}

func stringSet(values map[string]bool) []string {
	keys := []string{}

	for k := range values {
		keys = append(keys, k)
	}

	slices.Sort(keys)
	return keys
}

func procField(path, pattern string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	m := regexp.MustCompile(pattern).FindStringSubmatch(string(b))
	if m == nil {
		return "", fmt.Errorf("cannot read %s", path)
	}

	return m[1], nil
}

func cpuInfo() (row, error) {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return nil, err
	}

	models, sockets, cores := map[string]bool{}, map[string]bool{}, map[string]bool{}
	n := 0

	for _, block := range strings.Split(string(b), "\n\n") {
		fields := map[string]string{}

		for _, line := range strings.Split(block, "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok {
				fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}

		if _, ok := fields["processor"]; !ok {
			continue
		}

		n++
		model := fields["model name"]
		if model == "" {
			model = fields["CPU part"]
		}

		models[model] = true
		if p, ok := fields["physical id"]; ok {
			sockets[p] = true
			if c, ok := fields["core id"]; ok {
				cores[p+":"+c] = true
			}
		}
	}

	if n == 0 {
		return nil, fmt.Errorf("CPU info missing")
	}

	return row{"logical_cpus": n, "models": stringSet(models), "sockets": stringSet(sockets), "cores": stringSet(cores)}, nil
}

func pick(v row, keys ...string) row {
	out := row{}

	for _, k := range keys {
		if x, ok := v[k]; ok {
			out[k] = x
		}
	}

	return out
}

func (r *runner) captureHostEnvironment(ctx context.Context, o options, plan []profile, config composeConfig) (environment, error) {
	e := environment{Version: environmentVersion, Harness: map[string]string{}, ApplicationConfig: map[string]string{}, Runtime: map[string]runtimeEnvironment{}, Limits: row{}}
	var err error
	if e.Workload, err = workload(o, plan); err != nil {
		return e, err
	}

	cpu, err := cpuInfo()
	if err != nil {
		return e, err
	}

	ram, err := procField("/proc/meminfo", `(?m)^MemTotal:\s+(\d+)`)
	if err != nil {
		return e, err
	}

	affinity, err := procField("/proc/self/status", `(?m)^Cpus_allowed_list:\s+([^\n]+)`)
	if err != nil {
		return e, err
	}

	kernel, err := r.output(ctx, "uname", "-r")
	if err != nil {
		return e, err
	}

	machine, err := r.output(ctx, "uname", "-m")
	if err != nil {
		return e, err
	}

	filesystem, err := r.output(ctx, "findmnt", "-n", "-T", r.root, "-o", "FSTYPE,SOURCE")
	if err != nil {
		return e, err
	}

	var fs syscall.Statfs_t
	if err = syscall.Statfs(r.root, &fs); err != nil {
		return e, err
	}

	docker, err := decode[row](r.output(ctx, "docker", "info", "--format", "{{json .}}"))
	if err != nil {
		return e, err
	}

	backing := row{}
	if statuses, ok := docker["DriverStatus"].([]any); ok {
		for _, v := range statuses {
			pair, ok := v.([]any)
			if ok && len(pair) == 2 {
				if key, ok := pair[0].(string); ok && slices.Contains([]string{"Backing Filesystem", "Supports d_type", "Native Overlay Diff"}, key) {
					backing[key] = pair[1]
				}
			}
		}
	}

	e.Host = row{
		"kernel":   kernel,
		"machine":  machine,
		"cpu":      cpu,
		"affinity": affinity,
		"ram_kib":  ram,
		"disk": row{
			"filesystem":     filesystem,
			"capacity_bytes": fs.Blocks * uint64(fs.Bsize),
			"block_size":     fs.Bsize,
		},
		"docker": pick(docker,
			"NCPU", "MemTotal", "Driver", "OperatingSystem",
			"KernelVersion", "CgroupDriver", "CgroupVersion", "ServerVersion",
		),
		"docker_filesystem": backing,
	}
	exe, err := exec.LookPath(o.Vegeta)
	if err != nil {
		return e, err
	}

	vh, err := sha(exe)
	if err != nil {
		return e, err
	}

	goVersion, err := r.output(ctx, "go", "version")
	if err != nil {
		return e, err
	}

	composeVersion, err := r.output(ctx, "docker", "compose", "version", "--short")
	if err != nil {
		return e, err
	}

	fakeVersion, err := r.output(ctx, "go", "list", "-m", "-f", "{{.Version}}", "github.com/brianvoe/gofakeit/v7")
	if err != nil {
		return e, err
	}

	e.Tools = row{"go": goVersion, "runner_go": runtime.Version(), "compose": composeVersion, "vegeta_sha256": vh, "gofakeit": fakeVersion}

	for name, raw := range config.Services {
		v, err := decode[row](string(raw), nil)
		if err != nil {
			return e, err
		}

		e.Limits[name] = pick(v, "cpus", "cpu_quota", "cpu_period", "cpu_shares", "cpuset", "mem_limit", "mem_reservation", "memswap_limit", "pids_limit", "deploy")
	}

	names := append([]string{}, harness...)
	entries, err := os.ReadDir(r.path("cmd", "benchmark"))
	if err != nil {
		return e, err
	}

	for _, v := range entries {
		if strings.HasSuffix(v.Name(), ".go") && !strings.HasSuffix(v.Name(), "_test.go") {
			names = append(names, "cmd/benchmark/"+v.Name())
		}
	}

	for _, name := range names {
		h, err := sha(r.path(name))
		if err != nil {
			return e, err
		}

		e.Harness[name] = h
	}

	rabbitHash, err := sha(filepath.Join(r.root, "deployments", "rabbitmq", "definitions.json"))
	if err != nil {
		return e, err
	}
	e.Harness["deployments/rabbitmq/definitions.json"] = rabbitHash

	for _, name := range apps {
		h, err := sha(filepath.Join(r.root, "configs", name+".yaml"))
		if err != nil {
			return e, err
		}

		e.ApplicationConfig[name] = h
	}

	commit, err := r.output(ctx, "git", "rev-parse", "HEAD")
	if err != nil {
		return e, err
	}

	diff, err := r.output(ctx, "git", "diff", "--binary", "HEAD")
	if err != nil {
		return e, err
	}

	sqlHash, err := sha(r.path("sql", "explain-feed.sql"))
	if err != nil {
		return e, err
	}

	e.Source = row{"commit": commit, "working_tree": hashText(diff), "explain_sql_sha256": sqlHash}
	// JSON normalization keeps numbers comparable to passports read from disk.
	e.Host, err = normalize(e.Host)
	if err != nil {
		return e, err
	}

	e.Limits, err = normalize(e.Limits)
	return e, err
}

func (r *runner) pgSettings(ctx context.Context) (row, error) {
	return query[row](ctx, r, `SELECT jsonb_object_agg(name, jsonb_build_object('value', setting, 'unit', unit))
 FROM pg_settings WHERE category LIKE 'Query Tuning%' OR category LIKE 'Resource Usage%'
 OR name IN ('server_version','max_connections','synchronous_commit','fsync','full_page_writes','shared_preload_libraries','checkpoint_timeout','log_min_duration_statement','log_statement','log_line_prefix','log_min_messages','track_io_timing','track_counts','track_activity_query_size','track_functions')
 OR name LIKE 'autovacuum%' OR name LIKE 'wal_%' OR name LIKE 'checkpoint_%' OR name LIKE 'pg_stat_statements.%'`, false)
}

func (r *runner) captureRuntimeEnvironment(ctx context.Context, folder string) (runtimeEnvironment, error) {
	p := runtimeEnvironment{InfrastructureImages: map[string]string{}, ApplicationImages: map[string]string{}, Limits: row{}}
	containers, err := r.containers(ctx, true)
	if err != nil {
		return p, err
	}

	seen := map[string]bool{}

	for _, c := range containers {
		l := c.Config.Labels
		service := l["com.docker.compose.service"]
		if l["com.docker.compose.project"] != project || l["com.docker.compose.project.working_dir"] != r.root || seen[service] {
			return p, fmt.Errorf("unexpected container in passport %s", service)
		}

		seen[service] = true
		if slices.Contains(apps, service) {
			p.ApplicationImages[service] = c.Image
		} else {
			p.InfrastructureImages[service] = c.Image
		}

		p.Limits[service] = pick(row(c.HostConfig), "NanoCpus", "CpuQuota", "CpuPeriod", "CpuShares", "CpusetCpus", "Memory", "MemoryReservation", "MemorySwap", "PidsLimit")
	}

	for _, name := range append(append([]string{}, apps...), "db", "rabbitmq", "seaweedfs", "prometheus", "grafana", "node-exporter", "postgres-exporter") {
		if !seen[name] {
			return p, fmt.Errorf("missing container %s", name)
		}
	}

	p.PostgresSettings, err = r.pgSettings(ctx)
	if err != nil {
		return p, err
	}

	ddl, err := r.coOutput(ctx, "exec", "-T", "db", "pg_dump", "-U", "perf", "-d", "ulr_perf", "--schema-only", "--no-owner", "--no-acl")
	if err != nil {
		return p, err
	}

	lines := []string{}

	for _, line := range strings.Split(ddl, "\n") {
		if !strings.HasPrefix(line, `\restrict `) && !strings.HasPrefix(line, `\unrestrict `) {
			lines = append(lines, line)
		}
	}

	ddl = strings.Join(lines, "\n") + "\n"
	if err = os.MkdirAll(folder, 0700); err != nil {
		return p, err
	}

	if err = os.WriteFile(filepath.Join(folder, "schema.sql"), []byte(ddl), 0600); err != nil {
		return p, err
	}

	p.SchemaSHA256 = hashText(ddl)
	return p, nil
}

type change struct {
	Field     string `json:"field"`
	Baseline  any    `json:"baseline"`
	Candidate any    `json:"candidate"`
	Profile   string `json:"profile,omitempty"`
}

func diffValues(before, after any, scope string) []change {
	if reflect.DeepEqual(before, after) {
		return nil
	}

	a, ok := before.(row)
	if v, yes := before.(map[string]string); yes {
		a = row{}

		for k, x := range v {
			a[k] = x
		}

		ok = true
	}

	b, ok2 := after.(row)
	if v, yes := after.(map[string]string); yes {
		b = row{}

		for k, x := range v {
			b[k] = x
		}

		ok2 = true
	}

	if !ok {
		if v, yes := before.(map[string]any); yes {
			a = row(v)
			ok = true
		}
	}

	if !ok2 {
		if v, yes := after.(map[string]any); yes {
			b = row(v)
			ok2 = true
		}
	}

	if ok && ok2 {
		keys := map[string]bool{}

		for k := range a {
			keys[k] = true
		}

		for k := range b {
			keys[k] = true
		}

		var result []change

		for _, k := range stringSet(keys) {
			result = append(result, diffValues(a[k], b[k], scope+"."+k)...)
		}

		return result
	}

	return []change{{Field: scope, Baseline: before, Candidate: after}}
}

func hostDiff(a, b environment) []change {
	lists := []struct {
		name string
		a, b any
	}{{"version", a.Version, b.Version}, {"workload", a.Workload, b.Workload}, {"host", a.Host, b.Host}, {"tools", a.Tools, b.Tools}, {"limits", a.Limits, b.Limits}, {"harness", a.Harness, b.Harness}, {"application_config", a.ApplicationConfig, b.ApplicationConfig}}
	result := []change{}

	for _, v := range lists {
		result = append(result, diffValues(v.a, v.b, v.name)...)
	}

	return result
}

func allowSettings(s string) map[string]bool {
	m := map[string]bool{}

	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			m[v] = true
		}
	}

	return m
}

func runtimeDiff(a, b runtimeEnvironment, allow map[string]bool) (bad, changed []change, err error) {
	bad = append(diffValues(a.InfrastructureImages, b.InfrastructureImages, "infrastructure_images"), diffValues(a.Limits, b.Limits, "limits")...)

	for k := range allow {
		if k == "server_version" || a.PostgresSettings[k] == nil || b.PostgresSettings[k] == nil {
			return nil, nil, fmt.Errorf("invalid ALLOW_PG_SETTINGS: %s", k)
		}
	}

	keys := map[string]bool{}

	for k := range a.PostgresSettings {
		keys[k] = true
	}

	for k := range b.PostgresSettings {
		keys[k] = true
	}

	for _, k := range stringSet(keys) {
		d := diffValues(a.PostgresSettings[k], b.PostgresSettings[k], "postgres_settings."+k)
		if allow[k] {
			changed = append(changed, d...)
		} else {
			bad = append(bad, d...)
		}
	}

	changed = append(changed, diffValues(a.SchemaSHA256, b.SchemaSHA256, "schema_sha256")...)
	changed = append(changed, diffValues(a.ApplicationImages, b.ApplicationImages, "application_images")...)
	return
}

func (r *runner) completed(value string) (string, environment, error) {
	var empty environment
	if value == "" {
		return "", empty, fmt.Errorf("specify completed suite folder")
	}

	path := value
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.root, value)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			path = r.path(value)
		}
	}

	state, err := readJSON[suiteState](filepath.Join(path, "suite.json"))
	if err != nil {
		return "", empty, err
	}

	env, err := readJSON[environment](filepath.Join(path, "environment.json"))
	if err != nil {
		return "", empty, err
	}

	profiles, ok := env.Workload["profiles"].(map[string]any)
	if !ok || env.Version != environmentVersion || len(profiles) == 0 || len(profiles) != len(env.Runtime) || state.Status != "passed" {
		return "", empty, fmt.Errorf("incomplete or failed suite")
	}

	expected := map[string]bool{}

	for mode := range profiles {
		if _, ok := env.Runtime[mode]; !ok {
			return "", empty, fmt.Errorf("missing runtime passport")
		}

		for _, scenario := range append([]string{"write"}, scenarios...) {
			expected[mode+"/"+scenario] = true
		}
	}

	for _, run := range state.Runs {
		k := run.Profile + "/" + run.Scenario
		if run.Status != "passed" || !expected[k] {
			return "", empty, fmt.Errorf("unexpected or incomplete scenario %s", k)
		}

		delete(expected, k)
	}

	if len(expected) != 0 {
		return "", empty, fmt.Errorf("missing scenarios")
	}

	real, err := filepath.EvalSymlinks(path)
	return real, env, err
}

type comparison struct {
	Baseline        string   `json:"baseline,omitempty"`
	Comparable      bool     `json:"comparable"`
	Mismatches      []change `json:"mismatches"`
	RecordedChanges []change `json:"recorded_changes"`
}

func (r *runner) compareCompleted(o options) error {
	p, a, err := r.completed(o.Baseline)
	if err != nil {
		return err
	}

	q, b, err := r.completed(o.Candidate)
	if err != nil {
		return err
	}

	if p == q {
		return fmt.Errorf("select two different suites")
	}

	c := comparison{Baseline: o.Baseline, Mismatches: hostDiff(a, b), RecordedChanges: diffValues(a.Source, b.Source, "source")}

	for mode, v := range a.Runtime {
		if other, ok := b.Runtime[mode]; ok {
			bad, changed, e := runtimeDiff(v, other, allowSettings(o.AllowPG))
			if e != nil {
				return e
			}

			c.add(mode, bad, changed)
		}
	}

	c.Comparable = len(c.Mismatches) == 0
	if b, e := json.MarshalIndent(c, "", "  "); e == nil {
		fmt.Println(string(b))
	}

	if !c.Comparable {
		return fmt.Errorf("suite environments differ")
	}

	return nil
}

func (c *comparison) add(mode string, bad, changed []change) {
	for _, x := range bad {
		x.Profile = mode
		c.Mismatches = append(c.Mismatches, x)
	}

	for _, x := range changed {
		x.Profile = mode
		c.RecordedChanges = append(c.RecordedChanges, x)
	}
}
