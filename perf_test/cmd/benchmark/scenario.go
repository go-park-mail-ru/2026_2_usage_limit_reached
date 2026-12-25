package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

type postRow struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Searchable bool   `json:"searchable"`
}
type postCheck struct {
	Expected               int            `json:"expected"`
	Rows                   int            `json:"rows"`
	Missing                []string       `json:"missing"`
	Unexpected             []string       `json:"unexpected"`
	DuplicateTitles        map[string]int `json:"duplicate_titles"`
	NotPublished           int            `json:"not_published"`
	WithoutSearchText      int            `json:"without_search_text"`
	WithoutSuccessResponse []string       `json:"without_success_response"`
	ResponseWithoutRow     []string       `json:"response_without_row"`
	DuplicateResponseIDs   int            `json:"duplicate_response_ids"`
}

func difference(a, b map[string]bool) []string {
	out := []string{}

	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}

	slices.Sort(out)
	return out
}

func checkPosts(expected map[string]bool, rows []postRow, ids []string) postCheck {
	c := postCheck{Expected: len(expected), Rows: len(rows), DuplicateTitles: map[string]int{}}
	actual, actualIDs, returned := map[string]bool{}, map[string]bool{}, map[string]bool{}
	titles := map[string]int{}

	for _, p := range rows {
		actual[p.Title] = true
		actualIDs[p.ID] = true
		titles[p.Title]++
		if p.Status != "published" {
			c.NotPublished++
		}

		if !p.Searchable {
			c.WithoutSearchText++
		}
	}

	for title, n := range titles {
		if n > 1 {
			c.DuplicateTitles[title] = n
		}
	}

	for _, id := range ids {
		returned[id] = true
	}

	c.Missing = difference(expected, actual)
	c.Unexpected = difference(actual, expected)
	c.WithoutSuccessResponse = difference(actualIDs, returned)
	c.ResponseWithoutRow = difference(returned, actualIDs)
	c.DuplicateResponseIDs = len(ids) - len(returned)
	return c
}

func (c postCheck) valid() bool {
	return c.Rows == c.Expected &&
		len(c.Missing)+len(c.Unexpected)+len(c.DuplicateTitles)+
			c.NotPublished+c.WithoutSearchText+len(c.WithoutSuccessResponse)+
			len(c.ResponseWithoutRow)+c.DuplicateResponseIDs == 0
}

func (r *runner) verifyPosts(ctx context.Context, folder string, expected map[string]bool, ids []string) error {
	rows, err := sqlFile[[]postRow](ctx, r, "verify-posts.sql")
	if err != nil {
		return err
	}

	check := checkPosts(expected, rows, ids)
	if err = writeJSON(filepath.Join(folder, "post-check.json"), check); err != nil {
		return err
	}

	if !check.valid() {
		return fmt.Errorf("post check failed: %s", folder)
	}

	return nil
}

func (r *runner) verifyFeed(ctx context.Context, scenario, filename string) error {
	term, ok := terms[scenario]
	if !ok {
		return fmt.Errorf("unknown read scenario")
	}

	cond := ""
	if term != "" {
		cond = fmt.Sprintf("AND (title ILIKE '%%%s%%' OR search_text ILIKE '%%%s%%')", term, term)
	}

	q := fmt.Sprintf(`SELECT COALESCE(json_agg(id ORDER BY published_at DESC,id DESC),'[]'::json)
 FROM (SELECT id,published_at FROM post WHERE status='published' %s
 AND (publication_ends_at IS NULL OR publication_ends_at > statement_timestamp())
 ORDER BY published_at DESC,id DESC LIMIT 20) p`, cond)
	expected, err := query[[]string](ctx, r, q, false)
	if err != nil {
		return err
	}

	var feed struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err = r.get(ctx, feedURL(scenario), &feed); err != nil {
		return err
	}

	actual := []string{}

	for _, p := range feed.Items {
		actual = append(actual, p.ID)
	}

	if !slices.Equal(actual, expected) {
		return fmt.Errorf("feed %s mismatch: got %v want %v", scenario, actual, expected)
	}

	return writeJSON(filename, map[string]any{"scenario": scenario, "ids": actual})
}

func (r *runner) waitOutbox(ctx context.Context) error {
	return retry(ctx, 180*time.Second, func(c context.Context) error {
		pending, err := query[int](c, r, `SELECT (SELECT count(*) FROM content_event_outbox WHERE published_at IS NULL)+(SELECT count(*) FROM monetization_event_outbox WHERE published_at IS NULL)`, false)
		if err != nil {
			return err
		}

		if pending != 0 {
			return fmt.Errorf("outbox: %d pending events", pending)
		}

		return nil
	})
}

func (r *runner) generate(ctx context.Context, o options, target string) error {
	return r.run(ctx, "go", "run", "./perf_test/cmd/generate",
		"-authors", strconv.Itoa(o.Authors),
		"-posts", strconv.Itoa(o.Posts),
		"-seed", strconv.Itoa(o.Seed),
		"-offset", strconv.Itoa(o.Offset),
		"-out", target,
	)
}

func expectedTitles(path string, want int) (_ map[string]bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer func() { err = errors.Join(err, f.Close()) }()
	titles := map[string]bool{}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scan.Scan() {
		var v struct {
			Method, URL string
			Body        []byte
		}
		if err := json.Unmarshal(scan.Bytes(), &v); err != nil {
			return nil, err
		}

		if v.Method != "POST" || v.URL != content+"/posts" {
			return nil, fmt.Errorf("unexpected target")
		}

		var p struct{ Title string }
		if err := json.Unmarshal(v.Body, &p); err != nil {
			return nil, err
		}

		if p.Title == "" || titles[p.Title] {
			return nil, fmt.Errorf("duplicate/empty title")
		}

		titles[p.Title] = true
	}

	if err = scan.Err(); err != nil {
		return nil, err
	}

	if len(titles) != want {
		return nil, fmt.Errorf("expected %d targets, got %d", want, len(titles))
	}

	return titles, nil
}

func nextTargets(scan *bufio.Scanner, path string, n int) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, f.Close()) }()
	writer := bufio.NewWriter(f)

	for i := 0; i < n; i++ {
		if !scan.Scan() {
			return errors.Join(scan.Err(), fmt.Errorf("not enough targets"))
		}

		if _, err = fmt.Fprintln(writer, scan.Text()); err != nil {
			return err
		}
	}

	return writer.Flush()
}

func (r *runner) environmentText(ctx context.Context, folder string, o options) (err error) {
	f, err := os.Create(filepath.Join(folder, "environment.txt"))
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, f.Close()) }()

	for _, cmd := range [][]string{{"uname", "-a"}, {"cat", "/proc/cpuinfo"}, {"free", "-b"}, {"git", "rev-parse", "HEAD"}, {"go", "version"}, {o.Vegeta, "-version"}, {"docker", "version"}} {
		if err = r.exec(ctx, nil, nil, f, cmd[0], cmd[1:]...); err != nil {
			return err
		}
	}

	if err = r.compose(ctx, nil, f, "ps"); err != nil {
		return err
	}

	return r.compose(ctx, nil, f, "images")
}

func (r *runner) benchmark(ctx context.Context, o options, scenario, raw, folder string) (results []loadtest.Summary, err error) {
	write := scenario == "write"
	amount := o.Seconds
	if write {
		amount = o.Posts
	}

	steps, err := parseProfile(raw, o.Rate, amount)
	if err != nil {
		return nil, err
	}

	if write && sumSteps(steps) != o.Posts {
		return nil, fmt.Errorf("write profile must sum to POSTS")
	}

	count, err := query[int](ctx, r, "SELECT count(*) FROM post", false)
	if err != nil {
		return nil, err
	}

	if write && count != 0 {
		return nil, fmt.Errorf("database already contains %d posts; reset test stand first", count)
	}

	if !write && count != o.Posts {
		return nil, fmt.Errorf("expected %d posts, found %d", o.Posts, count)
	}

	if err = r.waitReady(ctx); err != nil {
		return nil, err
	}

	if !write {
		if err = r.waitOutbox(ctx); err != nil {
			return nil, err
		}
	}

	if err = os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}

	fmt.Println("Results:", folder)
	if err = writeJSON(filepath.Join(folder, "settings.json"), map[string]any{"options": o, "scenario": scenario, "steps": steps, "post_count_before": count}); err != nil {
		return nil, err
	}

	settings, err := r.pgSettings(ctx)
	if err != nil {
		return nil, err
	}

	if err = writeJSON(filepath.Join(folder, "postgres-settings.json"), settings); err != nil {
		return nil, err
	}

	if err = r.environmentText(ctx, folder, o); err != nil {
		return nil, err
	}

	expected := map[string]bool{}
	var ids []string
	start := loadtest.Timestamp(time.Now())
	var loadStart, loadEnd, measuredEnd float64
	var collector *statsCollector
	results = []loadtest.Summary{}
	defer func() {
		end := measuredEnd
		if end == 0 {
			end = loadtest.Timestamp(time.Now())
		}

		diagnosticCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		diagnostics := map[string]string{}
		collect := func(name string, e error) {
			if e != nil {
				diagnostics[name] = e.Error()
			}
		}
		if loadStart != 0 {
			if loadEnd == 0 {
				loadEnd = end
				_ = sleep(diagnosticCtx, time.Duration(o.Settle)*time.Second)
				end = loadtest.Timestamp(time.Now())
			}

			collect("intervals", writeJSON(filepath.Join(folder, "intervals.json"), map[string]float64{"start": start, "load_start": loadStart, "load_end": loadEnd, "end": end}))
		}

		if write && len(expected) > 0 {
			if _, e := os.Stat(filepath.Join(folder, "post-check.json")); os.IsNotExist(e) {
				collect("posts", r.verifyPosts(diagnosticCtx, folder, expected, ids))
			}
		}

		if collector != nil {
			collector.finish()
			if loadStart != 0 {
				collect("docker stats", collector.save(folder, start, end, loadStart, loadEnd, results))
			}
		}

		collect("logs", r.saveLogs(diagnosticCtx, folder, start, end))
		if loadStart != 0 {
			collect("prometheus", r.exportMetrics(diagnosticCtx, folder, start, end, loadStart, loadEnd, results))
		}

		if len(diagnostics) > 0 {
			_ = writeJSON(filepath.Join(folder, "diagnostic-errors.json"), diagnostics)
			err = errors.Join(err, fmt.Errorf("incomplete diagnostics: %v", diagnostics))
		}
	}()
	temp, err := os.MkdirTemp(folder, "targets-")
	if err != nil {
		return results, err
	}

	defer func() { err = errors.Join(err, os.RemoveAll(temp)) }()
	targets := filepath.Join(temp, "all.jsonl")
	if write {
		if err = r.generate(ctx, o, targets); err != nil {
			return results, err
		}

		expected, err = expectedTitles(targets, o.Posts)
		if err != nil {
			return results, err
		}

		if err = r.warmContentDependencies(ctx, targets); err != nil {
			return results, err
		}
	} else {
		if err = r.verifyFeed(ctx, scenario, filepath.Join(folder, "feed-check-before.json")); err != nil {
			return results, err
		}

		b, e := json.Marshal(map[string]string{"method": "GET", "url": feedURL(scenario)})
		if e != nil {
			return results, e
		}

		if e = os.WriteFile(targets, append(b, '\n'), 0600); e != nil {
			return results, e
		}
	}

	f, err := os.Open(targets)
	if err != nil {
		return results, err
	}

	defer func() { err = errors.Join(err, f.Close()) }()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64*1024), 4*1024*1024)
	start = loadtest.Timestamp(time.Now())
	statsSource, err := r.dockerStatsSource(ctx)
	if err != nil {
		return results, err
	}
	collector, err = startStatsCollector(ctx, statsSource)
	if err != nil {
		return results, fmt.Errorf("start Docker Stats: %w", err)
	}

	if err = sleep(ctx, time.Duration(o.Settle)*time.Second); err != nil {
		return results, err
	}

	loadStart = loadtest.Timestamp(time.Now())

	for i, step := range steps {
		stage := filepath.Join(folder, fmt.Sprintf("step-%02d", i+1))
		if err = os.Mkdir(stage, 0700); err != nil {
			return results, err
		}

		chunk := targets
		if write {
			chunk = filepath.Join(temp, "step.jsonl")
			if err = nextTargets(scan, chunk, step.Amount); err != nil {
				return results, err
			}
		}

		before, e := sqlFile[snapshot](ctx, r, "postgres-stats.sql")
		if e != nil {
			return results, e
		}

		if e = writeJSON(filepath.Join(stage, "db-before.json"), before); e != nil {
			return results, e
		}

		summary, stepIDs, e := loadtest.Attack(ctx, o.Vegeta, chunk, stage, step, write, o.MaxWorkers)
		if e != nil {
			return results, e
		}

		ids = append(ids, stepIDs...)
		results = append(results, summary)
		if e = writeJSON(filepath.Join(folder, "steps.json"), results); e != nil {
			return results, e
		}

		if e = sleep(ctx, 1200*time.Millisecond); e != nil {
			return results, e
		}

		after, e := sqlFile[snapshot](ctx, r, "postgres-stats.sql")
		if e != nil {
			return results, e
		}

		if e = writeJSON(filepath.Join(stage, "db-after.json"), after); e != nil {
			return results, e
		}

		delta, e := snapshotDelta(before, after)
		if e != nil {
			return results, e
		}

		if e = writeJSON(filepath.Join(stage, "db-delta.json"), delta); e != nil {
			return results, e
		}

		fmt.Printf("Step %d: %d/%d HTTP 200\n", i+1, summary.Successful, summary.RequestCount)
		if write && summary.RequestCount != step.Amount {
			return results, fmt.Errorf("not all targets submitted exactly once")
		}
	}

	if write && (scan.Scan() || scan.Err() != nil) {
		return results, fmt.Errorf("extra targets or read failure")
	}

	loadEnd = loadtest.Timestamp(time.Now())
	if err = sleep(ctx, time.Duration(o.Settle)*time.Second); err != nil {
		return results, err
	}

	measuredEnd = loadtest.Timestamp(time.Now())
	if write {
		if err = r.verifyPosts(ctx, folder, expected, ids); err != nil {
			return results, err
		}
	} else {
		if err = r.verifyFeed(ctx, scenario, filepath.Join(folder, "feed-check-after.json")); err != nil {
			return results, err
		}

		explain, e := sqlFile[json.RawMessage](ctx, r, "explain-feed.sql", "-v", fmt.Sprintf("search=%t", terms[scenario] != ""), "-v", "pattern=%"+terms[scenario]+"%")
		if e != nil {
			return results, e
		}

		if e = writeJSON(filepath.Join(folder, "explain.json"), explain); e != nil {
			return results, e
		}
	}

	for _, s := range results {
		if s.ErrorFraction != 0 {
			return results, fmt.Errorf("HTTP errors occurred; results saved")
		}
	}

	return results, nil
}
