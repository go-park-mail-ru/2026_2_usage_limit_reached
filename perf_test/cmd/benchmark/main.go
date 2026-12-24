package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
)

type options struct {
	ConfigPath   string `json:"config"`
	Authors      int    `json:"authors"`
	Posts        int    `json:"posts"`
	Seed         int    `json:"seed"`
	Offset       int    `json:"offset"`
	Rate         int    `json:"rate"`
	Seconds      int    `json:"seconds"`
	MaxWorkers   int    `json:"max_workers"`
	Settle       int    `json:"settle"`
	Mode         string `json:"mode"`
	Profile      string `json:"profile"`
	WriteProfile string `json:"write_profile"`
	ReadProfile  string `json:"read_profile"`
	Scenario     string `json:"scenario"`
	Vegeta       string `json:"vegeta"`
	Targets      string `json:"targets"`
	Baseline     string `json:"baseline"`
	Candidate    string `json:"candidate"`
	AllowPG      string `json:"allow_pg_settings"`
	Confirm      string `json:"confirm"`
	Reset        bool   `json:"reset_existing"`
	KeepRunning  bool   `json:"keep_running"`
}

func flags(name string, args []string) (options, error) {
	var o options
	f := flag.NewFlagSet(name, flag.ContinueOnError)

	f.StringVar(&o.ConfigPath, "config", defaultConfigPath, "experiment config (YAML)")

	f.IntVar(&o.Authors, "authors", 0, "authors")
	f.IntVar(&o.Posts, "posts", 0, "posts")
	f.IntVar(&o.Seed, "seed", 0, "seed")
	f.IntVar(&o.Offset, "offset", 0, "offset")

	f.IntVar(&o.Rate, "rate", 0, "requests per second")
	f.IntVar(&o.Seconds, "seconds", 0, "read duration")
	f.IntVar(&o.MaxWorkers, "max-workers", 0, "maximum Vegeta workers")
	f.IntVar(&o.Settle, "settle", 0, "seconds before/after load")

	f.StringVar(&o.Mode, "mode", "", "static, dynamic or both")
	f.StringVar(&o.Profile, "profile", "", "RPS:amount")
	f.StringVar(&o.WriteProfile, "write-profile", "", "RPS:posts")
	f.StringVar(&o.ReadProfile, "read-profile", "", "RPS:seconds")
	f.StringVar(&o.Scenario, "scenario", "feed", "feed, common, rare, title")
	f.StringVar(&o.Vegeta, "vegeta", "vegeta", "Vegeta executable")
	f.StringVar(&o.Targets, "targets", "perf_test/targets/posts.jsonl", "target output")

	f.StringVar(&o.Baseline, "baseline", "", "baseline suite")
	f.StringVar(&o.Candidate, "candidate", "", "candidate suite")
	f.StringVar(&o.AllowPG, "allow-pg-settings", "", "intentional PG setting changes")

	f.StringVar(&o.Confirm, "confirm", "", "reset confirmation")
	f.BoolVar(&o.Reset, "reset-existing", false, "allow clearing test volumes")
	f.BoolVar(&o.KeepRunning, "keep-running", false, "keep stand running")

	if err := f.Parse(args); err != nil {
		return o, err
	}

	if f.NArg() != 0 {
		return o, fmt.Errorf("unexpected arguments: %v", f.Args())
	}

	if needsConfig(name) {
		if err := o.applyConfig(f); err != nil {
			return o, err
		}
		if name != "generate" && o.Offset != 0 {
			return o, fmt.Errorf("OFFSET is only supported by generate")
		}
	}

	return o, nil
}

func (o options) validate() error {
	if o.Authors < 1 || o.Authors > 10000 || o.Posts < 1 || o.Seed < 1 ||
		o.Rate < 1 || o.Rate > int(^uint(0)>>1)/4 || o.Seconds < 1 ||
		o.MaxWorkers < 1 || o.Settle < 10 || o.Offset < 0 {
		return fmt.Errorf("invalid workload parameters, SETTLE must be >=10")
	}

	if !slices.Contains([]string{"static", "dynamic", "both"}, o.Mode) {
		return fmt.Errorf("invalid mode %s", o.Mode)
	}

	return nil
}

func (r *runner) execute(ctx context.Context, action string, o options) error {
	switch action {
	case "config":
		return r.co(ctx, "config", "--quiet")
	case "ps":
		return r.co(ctx, "ps", "-a")
	case "doctor":
		var err error
		o.Vegeta, err = r.resolveVegeta(ctx, o.Vegeta, false)
		if err != nil {
			return err
		}
		return r.doctor(ctx, o)
	case "compare":
		return r.compareCompleted(o)
	}

	release, err := r.lock()
	if err != nil {
		return err
	}

	defer release()

	switch action {
	case "tools", "benchmark", "write", "read", "test-benchmark", "test-integration", "start":
		o.Vegeta, err = r.resolveVegeta(ctx, o.Vegeta, true)
		if err != nil {
			return err
		}
	}

	switch action {
	case "tools":
		fmt.Println("Vegeta:", o.Vegeta)
		return nil
	case "benchmark":
		return r.fullRun(ctx, o)
	case "start":
		if _, _, err = r.preflight(ctx, o, true); err != nil {
			return err
		}
		return r.start(ctx)
	case "stop":
		return r.stop(ctx)
	case "reset":
		if o.Confirm != project {
			return fmt.Errorf("use make reset CONFIRM=ulr-perf")
		}
		return r.reset(ctx)
	case "prepare":
		if _, _, err = r.inspect(ctx, true); err != nil {
			return err
		}
		return r.prepare(ctx)
	case "generate":
		if err = o.validate(); err != nil {
			return err
		}
		if _, _, err = r.inspect(ctx, true); err != nil {
			return err
		}
		if err = r.waitHTTP(ctx); err != nil {
			return err
		}
		return r.generate(ctx, o, o.Targets)
	case "write", "read":
		if err = o.validate(); err != nil {
			return err
		}
		if _, _, err = r.preflight(ctx, o, true); err != nil {
			return err
		}
		scenario := o.Scenario
		if action == "write" {
			scenario = "write"
		} else if !slices.Contains(scenarios, scenario) {
			return fmt.Errorf("invalid read scenario")
		}
		_, err = r.benchmark(ctx, o, scenario, o.Profile, r.path("results", resultName(scenario)))
		return err
	case "test-generators":
		return r.run(ctx, "go", "test", "-short", "-count=1", "./perf_test/cmd/generate")
	case "test-benchmark":
		return r.exec(ctx, append(os.Environ(), "PERF_TEST_VEGETA="+o.Vegeta), nil, os.Stdout, "go", "test", "-count=1", "./perf_test/cmd/benchmark", "./perf_test/internal/loadtest")
	case "test-integration":
		if _, _, err = r.inspect(ctx, true); err != nil {
			return err
		}
		if err = r.co(ctx, "up", "-d", "--wait", "--wait-timeout", "180", "db"); err != nil {
			return err
		}
		if err = r.runningPorts(ctx, "db"); err != nil {
			return err
		}
		env := append(os.Environ(), "PERF_TEST_DATABASE_URL=postgres://perf:perf-local-only@127.0.0.1:15432/ulr_perf?sslmode=disable", "PERF_TEST_VEGETA="+o.Vegeta)
		return r.exec(ctx, env, nil, os.Stdout, "go", "test", "-count=1", "-run", "^(TestPostgreSQLIntegration|TestVegetaIntegration|TestBenchmarkCLIIntegration)$", "./perf_test/cmd/generate")
	default:
		return fmt.Errorf("unknown command %q", action)
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: benchmark <doctor|benchmark|start|write|read|prepare|generate|stop|reset|compare|test-benchmark>")
		os.Exit(2)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	o, err := flags(os.Args[1], os.Args[2:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}

	if err == nil {
		var root string
		root, err = findRoot()
		if err == nil {
			if filepath.IsAbs(o.Vegeta) {
				o.Vegeta = filepath.Clean(o.Vegeta)
			}

			err = newRunner(root).execute(ctx, os.Args[1], o)
		}
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if ctx.Err() != nil {
			os.Exit(130)
		}

		os.Exit(1)
	}
}
