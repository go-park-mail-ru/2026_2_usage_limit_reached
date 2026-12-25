package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

type profile struct {
	Mode  string          `json:"mode"`
	Write []loadtest.Step `json:"write"`
	Read  []loadtest.Step `json:"read"`
}

func sumSteps(steps []loadtest.Step) int {
	n := 0

	for _, p := range steps {
		n += p.Amount
	}

	return n
}

func dynamic(steps []loadtest.Step) bool {
	if len(steps) < 2 {
		return false
	}

	for _, s := range steps[1:] {
		if s.Rate != steps[0].Rate {
			return true
		}
	}

	return false
}

func profileString(steps []loadtest.Step) string {
	parts := []string{}

	for _, s := range steps {
		parts = append(parts, fmt.Sprintf("%d:%d", s.Rate, s.Amount))
	}

	return strings.Join(parts, ",")
}

func profiles(o options) ([]profile, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}

	plan := []profile{}
	if o.Mode == "static" || o.Mode == "both" {
		plan = append(plan, profile{"static", []loadtest.Step{{Rate: o.Rate, Amount: o.Posts}}, []loadtest.Step{{Rate: o.Rate, Amount: o.Seconds}}})
	}

	if o.Mode == "dynamic" || o.Mode == "both" {
		rates := []int{max(1, o.Rate/2), o.Rate, o.Rate * 2, o.Rate * 4}
		write, read := []loadtest.Step{}, []loadtest.Step{}

		for i, r := range rates {
			n := o.Posts / len(rates)
			if i < o.Posts%len(rates) {
				n++
			}

			if n > 0 {
				write = append(write, loadtest.Step{Rate: r, Amount: n})
			}

			read = append(read, loadtest.Step{Rate: r, Amount: o.Seconds})
		}

		var err error
		if o.WriteProfile != "" {
			write, err = parseProfile(o.WriteProfile, o.Rate, o.Posts)
			if err != nil {
				return nil, err
			}
		}

		if o.ReadProfile != "" {
			read, err = parseProfile(o.ReadProfile, o.Rate, o.Seconds)
			if err != nil {
				return nil, err
			}
		}

		if sumSteps(write) != o.Posts || !dynamic(write) || !dynamic(read) {
			return nil, fmt.Errorf("dynamic profiles need different rates; write amounts must sum to POSTS")
		}

		plan = append(plan, profile{"dynamic", write, read})
	}

	return plan, nil
}

type runEntry struct {
	Profile  string `json:"profile"`
	Scenario string `json:"scenario"`
	Result   string `json:"result"`
	Status   string `json:"status"`
}
type suiteState struct {
	Status       string     `json:"status"`
	Settings     options    `json:"settings"`
	Profiles     []profile  `json:"profiles"`
	Runs         []runEntry `json:"runs"`
	Error        string     `json:"error,omitempty"`
	CleanupError string     `json:"cleanup_error,omitempty"`
}
type summaryRow struct {
	Profile, Scenario, Result string
	Step                      int
	Summary                   loadtest.Summary
}

func saveSummary(folder string, rows []summaryRow) (err error) {
	f, err := os.Create(filepath.Join(folder, "summary.csv"))
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, f.Close()) }()
	w := csv.NewWriter(f)
	if err = w.Write([]string{
		"profile", "scenario", "step",
		"requested_rps", "actual_rps", "successful_rps",
		"request_count", "successful", "error_fraction",
		"p50_ms", "p95_ms", "p99_ms", "elapsed_seconds", "result",
	}); err != nil {
		return err
	}

	d := strconv.Itoa
	fstr := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

	for _, row := range rows {
		s := row.Summary
		if err = w.Write([]string{
			row.Profile, row.Scenario, d(row.Step),
			d(s.RequestedRPS), fstr(s.ActualRPS), fstr(s.SuccessfulRPS),
			d(s.RequestCount), d(s.Successful), fstr(s.ErrorFraction),
			fstr(s.P50MS), fstr(s.P95MS), fstr(s.P99MS), fstr(s.ElapsedSeconds),
			row.Result,
		}); err != nil {
			return err
		}
	}

	w.Flush()
	return w.Error()
}

func (r *runner) fullRun(ctx context.Context, o options) (err error) {
	plan, err := profiles(o)
	if err != nil {
		return err
	}

	config, exists, err := r.preflight(ctx, o, false)
	if err != nil {
		return err
	}

	allow := allowSettings(o.AllowPG)
	var ref *environment
	if o.Baseline != "" {
		_, e, e2 := r.completed(o.Baseline)
		if e2 != nil {
			return e2
		}

		ref = &e
	} else if len(allow) > 0 {
		return fmt.Errorf("ALLOW_PG_SETTINGS requires BASELINE")
	}

	env, err := r.captureHostEnvironment(ctx, o, plan, config)
	if err != nil {
		return err
	}

	folder := r.path("results", resultName("suite"))
	if err = os.MkdirAll(folder, 0700); err != nil {
		return err
	}

	fmt.Println("Suite:", folder)
	return runSuite(ctx, r, o, plan, exists, env, ref, folder)
}

type suiteOperations interface {
	reset(context.Context) error
	start(context.Context) error
	captureRuntimeEnvironment(context.Context, string) (runtimeEnvironment, error)
	dedicated(context.Context) error
	benchmark(context.Context, options, string, string, string) ([]loadtest.Summary, error)
	stop(context.Context) error
	saveStartup(context.Context, string)
}

func (r *runner) saveStartup(ctx context.Context, path string) {
	f, err := os.Create(path)
	if err != nil {
		return
	}

	defer func() {
		if err := f.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "Could not close startup log:", err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_ = r.compose(ctx, nil, f, "logs", "--no-color", "--timestamps")
}

func runSuite(ctx context.Context, r suiteOperations, o options, plan []profile, exists bool, env environment, ref *environment, folder string) (err error) {
	allow := allowSettings(o.AllowPG)
	state := suiteState{Status: "running", Settings: o, Profiles: plan, Runs: []runEntry{}}
	rows := []summaryRow{}
	c := comparison{Baseline: o.Baseline, Mismatches: []change{}, RecordedChanges: []change{}}
	saveState := func() error { return writeJSON(filepath.Join(folder, "suite.json"), state) }
	saveEnv := func() error { return writeJSON(filepath.Join(folder, "environment.json"), env) }
	checkComparison := func() error {
		c.Comparable = len(c.Mismatches) == 0
		if err := writeJSON(filepath.Join(folder, "comparison.json"), c); err != nil {
			return err
		}

		if !c.Comparable {
			return fmt.Errorf("incompatible environments; see comparison.json")
		}

		return nil
	}
	defer func() {
		if err != nil {
			state.Status = "failed"
			state.Error = err.Error()
		}

		err = errors.Join(err, saveSummary(folder, rows), saveState())
	}()
	if err = saveState(); err != nil {
		return err
	}

	if err = saveEnv(); err != nil {
		return err
	}

	if ref != nil {
		c.Mismatches = hostDiff(*ref, env)
		c.RecordedChanges = diffValues(ref.Source, env.Source, "source")
		if err = checkComparison(); err != nil {
			return err
		}
	}

	for i, p := range plan {
		if i > 0 || exists {
			if err = r.reset(ctx); err != nil {
				return err
			}
		}

		if err = r.start(ctx); err != nil {
			r.saveStartup(ctx, filepath.Join(folder, p.Mode+"-startup.log"))
			return err
		}

		rt, e := r.captureRuntimeEnvironment(ctx, filepath.Join(folder, p.Mode))
		if e != nil {
			return e
		}

		env.Runtime[p.Mode] = rt
		if err = saveEnv(); err != nil {
			return err
		}

		if ref != nil {
			bad, changed, e := runtimeDiff(ref.Runtime[p.Mode], rt, allow)
			if e != nil {
				return e
			}

			c.add(p.Mode, bad, changed)
			if err = checkComparison(); err != nil {
				return err
			}
		}

		for _, scenario := range append([]string{"write"}, scenarios...) {
			if err = r.dedicated(ctx); err != nil {
				return err
			}

			rel := filepath.Join(p.Mode, scenario)
			entry := runEntry{Profile: p.Mode, Scenario: scenario, Result: rel, Status: "running"}
			state.Runs = append(state.Runs, entry)
			if err = saveState(); err != nil {
				return err
			}

			steps := p.Read
			if scenario == "write" {
				steps = p.Write
			}

			results, e := r.benchmark(ctx, o, scenario, profileString(steps), filepath.Join(folder, rel))
			if e != nil {
				entry.Status = "failed"
			} else {
				entry.Status = "passed"
			}

			state.Runs[len(state.Runs)-1] = entry

			for i, s := range results {
				rows = append(rows, summaryRow{p.Mode, scenario, rel, i + 1, s})
			}

			if err = errors.Join(e, saveState(), saveSummary(folder, rows)); err != nil {
				return err
			}
		}
	}

	state.Status = "passed"
	if !o.KeepRunning {
		if e := r.stop(ctx); e != nil {
			state.CleanupError = e.Error()
			fmt.Fprintln(os.Stderr, "Could not stop test stand:", e)
		}
	}

	fmt.Println("Summary:", filepath.Join(folder, "summary.csv"))
	return nil
}

func (r *runner) doctor(ctx context.Context, o options) error {
	plan, err := profiles(o)
	if err != nil {
		return err
	}

	config, exists, err := r.preflight(ctx, o, false)
	if err != nil {
		return err
	}

	if o.Baseline != "" {
		_, ref, err := r.completed(o.Baseline)
		if err != nil {
			return err
		}

		env, err := r.captureHostEnvironment(ctx, o, plan, config)
		if err != nil {
			return err
		}

		if diff := hostDiff(ref, env); len(diff) > 0 {
			return fmt.Errorf("baseline environment mismatch: %+v", diff)
		}
	} else if o.AllowPG != "" {
		return fmt.Errorf("ALLOW_PG_SETTINGS requires BASELINE")
	}

	fmt.Println("Preflight OK. No containers or volumes changed.")
	if exists {
		fmt.Println("RESET=1 will erase only the test stand.")
	} else {
		fmt.Println("Test stand is clean.")
	}

	return nil
}
