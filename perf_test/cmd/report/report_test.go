package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/stretchr/testify/require"
)

func fixtureFile(t *testing.T, path, text string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(text), 0644))
}

func fixtureJSON(t *testing.T, path string, value any) {
	t.Helper()
	b, err := json.Marshal(value)
	require.NoError(t, err)
	fixtureFile(t, path, string(b))
}

func testSuite(t *testing.T) string {
	t.Helper()
	run := filepath.Join(t.TempDir(), "test-suite")
	state := suite{Status: "passed"}
	fixtureFile(t, filepath.Join(run, "summary.csv"), "profile,scenario,step\ndynamic,write,1\n")
	fixtureFile(t, filepath.Join(run, "environment.json"), `{}`)
	fixtureFile(t, filepath.Join(run, "dynamic/schema.sql"), "CREATE TABLE post(id uuid);")

	steps := []loadtest.Summary{
		{RequestedRPS: 5, ActualRPS: 4.9, RequestCount: 100, Successful: 100, Started: 110, Ended: 130, P95MS: 20, ElapsedSeconds: 20},
		{RequestedRPS: 10, ActualRPS: 9.8, RequestCount: 200, Successful: 200, Started: 135, Ended: 155, P95MS: 30, ElapsedSeconds: 20},
	}
	for _, scenario := range scenarios {
		rel := filepath.Join("dynamic", scenario)
		state.Runs = append(state.Runs, runEntry{"dynamic", scenario, rel, "passed"})
		folder := filepath.Join(run, rel)
		fixtureJSON(t, filepath.Join(folder, "steps.json"), steps)
		fixtureJSON(t, filepath.Join(folder, "intervals.json"), intervals{100, 109, 156, 170})
		fixtureFile(t, filepath.Join(folder, "db-errors.json"), `{"ERROR 12345":2}`)
		fixtureFile(t, filepath.Join(folder, "postgres-settings.json"), `{}`)
		fixtureFile(t, filepath.Join(folder, "services.log"), "not part of report")
		if scenario == "write" {
			fixtureFile(t, filepath.Join(folder, "post-check.json"), `{"expected":300,"rows":300}`)
		} else {
			fixtureFile(t, filepath.Join(folder, "explain.json"), `[{"Planning Time":0.125,"Execution Time":1.25,"Plan":{"Node Type":"Sort","Shared Hit Blocks":14,"Actual Rows":20}}]`)
			fixtureFile(t, filepath.Join(folder, "feed-check-before.json"), `{}`)
			fixtureFile(t, filepath.Join(folder, "feed-check-after.json"), `{}`)
		}
		for i, step := range steps {
			name := []string{"step-01", "step-02"}[i]
			fixtureFile(t, filepath.Join(folder, name, "db-delta.json"), `{"database":{"blks_hit":10,"blks_read":2,"size_bytes":{"before":1048576,"after":2097152}},"queries":[{"query":"SELECT 1","calls":10,"total_exec_time":9,"mean_exec_time_ms":0.9}]}`)
			fixtureJSON(t, filepath.Join(folder, name, "summary.json"), step)
			fixtureFile(t, filepath.Join(folder, name, "attack.bin"), "not part of report")
		}
		for id := 1; id <= 14; id++ {
			name := fmt.Sprintf("metric-%02d.json", id)
			fixtureFile(t, filepath.Join(folder, name), `{"title":"CPU & RAM","targets":[{"legend":"{{service}}","series":[{"metric":{"service":"db"},"values":[[105,"1"],[115,"2"],[120,"NaN"],[140,"3"],[165,"4"]]}],"summary":[{"labels":{"service":"db"},"before":1,"after":4,"during":{"samples":3,"mean":2,"max":3},"steps":[{"samples":2,"mean":2,"max":2},{"samples":1,"mean":3,"max":3}]}]}]}`)
		}
	}
	fixtureJSON(t, filepath.Join(run, "suite.json"), state)
	return run
}

func TestGenerateReport(t *testing.T) {
	t.Parallel()
	run := testSuite(t)
	out := filepath.Join(run, "report")
	require.NoError(t, generate(run, out))
	require.NoError(t, generate(run, out))
	root, err := os.ReadFile(filepath.Join(out, "README.md"))
	require.NoError(t, err)
	require.Contains(t, string(root), "| dynamic | [write](dynamic/write/README.md) | 2 | 10 / 9.80 | 200 / 200 |")
	page, err := os.ReadFile(filepath.Join(out, "dynamic/write/README.md"))
	require.NoError(t, err)
	require.Contains(t, string(page), "Записано постов: 300 из 300")
	require.Contains(t, string(page), "SELECT 1")
	require.Contains(t, string(page), "metric-14.svg")
	_, err = os.Stat(filepath.Join(out, "dynamic/write/services.log"))
	require.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(out, "dynamic/write/step-01/attack.bin"))
	require.True(t, os.IsNotExist(err))

	b, err := os.ReadFile(filepath.Join(out, "dynamic/write/metric-04.svg"))
	require.NoError(t, err)
	decoder := xml.NewDecoder(bytes.NewReader(b))
	for {
		_, err = decoder.Token()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
	}
	csv, err := os.ReadFile(filepath.Join(out, "dynamic/write/metrics-summary.csv"))
	require.NoError(t, err)
	require.Contains(t, string(csv), "CPU & RAM,db,мс,1000,4000,2,1,3000,3000")
}

func TestReportRejectsIncompleteRunAndManualOutput(t *testing.T) {
	t.Parallel()
	run := testSuite(t)
	out := filepath.Join(run, "report")
	fixtureFile(t, filepath.Join(out, "README.md"), "my own report")
	require.ErrorContains(t, generate(run, out), "manually written README")
	require.ErrorContains(t, generate(run, run), "must not overwrite")
	fixtureFile(t, filepath.Join(run, "suite.json"), `{"status":"failed"}`)
	require.ErrorContains(t, generate(run, filepath.Join(run, "failed-report")), "completed suite")
}

func TestChartDoesNotTurnMissingSamplesIntoZeros(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "metric.json")
	fixtureFile(t, p, `{"title":"IO < wait","targets":[{"legend":"{{device}}","series":[{"metric":{"device":"sda"},"values":[[1,"2"],[2,"NaN"],[3,"3"]]}]}]}`)
	panel, err := readJSON[metricPanel](p)
	require.NoError(t, err)
	data, found := renderSVG(panel, units[10], intervals{Start: 0, End: 4}, nil)
	require.True(t, found)
	require.NotContains(t, string(data), "NaN")
	require.Contains(t, string(data), "IO &lt; wait")
	// Each finite sample starts a separate path segment across the gap.
	line := strings.Split(string(data), "M305.00")
	require.Len(t, line, 2)
	require.Contains(t, line[1], "M745.00")
}
