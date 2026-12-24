package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/stretchr/testify/require"
)

func TestParseProfile(t *testing.T) {
	t.Parallel()
	got, err := parseProfile("20:100,40:200", 1, 1)
	require.NoError(t, err)
	require.Equal(t, []loadtest.Step{{Rate: 20, Amount: 100}, {Rate: 40, Amount: 200}}, got)
	got, err = parseProfile("", 40, 100)
	require.NoError(t, err)
	require.Equal(t, []loadtest.Step{{Rate: 40, Amount: 100}}, got)

	for _, raw := range []string{"0:1", "1:0", "1", "1:2,", "invalid", "1:-1"} {
		_, err := parseProfile(raw, 1, 1)
		require.Error(t, err, raw)
	}
}

func TestPostCheck(t *testing.T) {
	t.Parallel()
	c := checkPosts(map[string]bool{"a": true, "b": true}, []postRow{{ID: "1", Title: "a", Status: "published", Searchable: true}, {ID: "2", Title: "a", Status: "draft"}}, []string{"1"})
	require.Equal(t, []string{"b"}, c.Missing)
	require.Equal(t, map[string]int{"a": 2}, c.DuplicateTitles)
	require.Equal(t, 1, c.NotPublished)
	require.Equal(t, 1, c.WithoutSearchText)
	require.Equal(t, []string{"2"}, c.WithoutSuccessResponse)
	require.False(t, c.valid())
	require.True(t, checkPosts(map[string]bool{"a": true}, []postRow{{ID: "1", Title: "a", Status: "published", Searchable: true}}, []string{"1"}).valid())
}

func TestDeltaRows(t *testing.T) {
	t.Parallel()
	before := []row{{"id": "a", "calls": float64(5), "ms": float64(10), "size": float64(20)}}
	after := []row{{"id": "a", "calls": float64(8), "ms": float64(16), "size": float64(32)}, {"id": "b", "calls": float64(2), "ms": float64(1), "size": float64(10)}}
	rows, err := deltaRows(before, after, []string{"id"}, []string{"calls", "ms"}, []string{"size"})
	require.NoError(t, err)
	require.Equal(t, float64(3), rows[0]["calls"])
	require.Equal(t, row{"before": float64(20), "after": float64(32)}, rows[0]["size"])
	_, err = deltaRows(after, before, []string{"id"}, []string{"calls", "ms"}, nil)
	require.Error(t, err)
}

func TestSnapshotReset(t *testing.T) {
	t.Parallel()
	_, err := snapshotDelta(snapshot{StatementInfo: row{"dealloc": 0}}, snapshot{StatementInfo: row{"dealloc": 1}})
	require.Error(t, err)
}

func TestSeriesSummary(t *testing.T) {
	t.Parallel()
	var s metricSeries
	require.NoError(t, json.Unmarshal([]byte(`{"metric":{"service":"content"},"values":[[0,"4"],[5,"6"],[10,"NaN"],[15,"10"],[20,"5"]]}`), &s))
	got := summarize(s, 5, 15, []loadtest.Summary{{Started: 5, Ended: 15}})
	require.Equal(t, float64(4), *got.Before)
	require.Equal(t, float64(5), *got.After)
	require.Equal(t, 2, got.During.Samples)
	require.Equal(t, float64(8), *got.During.Mean)
	require.Equal(t, float64(10), *got.During.Max)
	require.Equal(t, got.During, got.Steps[0])
}

func TestMissingMetrics(t *testing.T) {
	t.Parallel()
	require.Error(t, validateMeasured(7, nil, nil))
	require.Error(t, validateMeasured(7, []metricSeries{{}}, []seriesStats{{}}))
	require.NoError(t, validateMeasured(10, []metricSeries{{}}, []seriesStats{{}}))
	require.Error(t, validateMeasured(6, []metricSeries{{}}, []seriesStats{{During: interval{Samples: 1}}}))
}

func TestMetricContract(t *testing.T) {
	t.Parallel()
	root, err := findRoot()
	require.NoError(t, err)
	path := filepath.Join(root, "perf_test", "monitoring")
	contract, err := readJSON[[]metricPanel](filepath.Join(path, "metrics.json"))
	require.NoError(t, err)
	var dash struct{ Panels []metricPanel }
	data, err := os.ReadFile(filepath.Join(path, "dashboards", "post-benchmark.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &dash))
	actual := map[int][]metricTarget{}

	for _, p := range dash.Panels {
		actual[p.ID] = p.Targets
	}

	for _, p := range contract {
		require.Equal(t, p.Targets, actual[p.ID])
	}
}

func TestChunkTargets(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	path := filepath.Join(folder, "targets")
	require.NoError(t, os.WriteFile(path, []byte("{\"method\":\"POST\",\"url\":\"http://127.0.0.1:18082/posts\",\"body\":\"eyJ0aXRsZSI6ImEifQ==\"}\n"), 0600))
	expected, err := expectedTitles(path, 1)
	require.NoError(t, err)
	require.True(t, expected["a"])
	_, err = expectedTitles(path, 2)
	require.Error(t, err)
}

type httpStub func(*http.Request) (*http.Response, error)

func (f httpStub) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestExportMissingMetrics(t *testing.T) {
	t.Parallel()
	root, err := findRoot()
	require.NoError(t, err)
	r := newRunner(root)
	r.client.Transport = httpStub(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"success","data":{"result":[]}}`)), Header: make(http.Header), Request: req}, nil
	})
	folder := t.TempDir()
	require.Error(t, r.exportMetrics(t.Context(), folder, 0, 30, 10, 20, []loadtest.Summary{{Unit: "posts", Started: 10, Ended: 20}}))
	missing, err := readJSON[[]string](filepath.Join(folder, "missing-metrics.json"))
	require.NoError(t, err)
	require.Len(t, missing, 19)
	files, err := filepath.Glob(filepath.Join(folder, "metric-*.json"))
	require.NoError(t, err)
	require.Len(t, files, 12)
}

func TestHTTPMetricNeedsMeasuredEndpoint(t *testing.T) {
	t.Parallel()
	series := []metricSeries{{}}
	stats := []seriesStats{{Labels: map[string]string{"method": "GET", "path": "/feed"}, During: interval{Samples: 3}}}
	require.Error(t, validateTarget(1, metricTarget{}, series, stats, []loadtest.Summary{{Unit: "posts", Started: 0, Ended: 1}}))
	require.NoError(t, validateTarget(1, metricTarget{}, series, stats, []loadtest.Summary{{Unit: "seconds", Started: 0, Ended: 1}}))
}
