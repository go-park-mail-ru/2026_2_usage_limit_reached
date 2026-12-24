package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHostDiff(t *testing.T) {
	t.Parallel()
	a := environment{Host: row{"cpu": 4}, Source: row{"commit": "a"}}
	b := environment{Host: row{"cpu": 8}, Source: row{"commit": "b"}}
	require.Equal(t, []change{{Field: "host.cpu", Baseline: 4, Candidate: 8}}, hostDiff(a, b))
}

func TestRuntimeChanges(t *testing.T) {
	t.Parallel()
	a := runtimeEnvironment{InfrastructureImages: map[string]string{"db": "a"}, ApplicationImages: map[string]string{"content": "old"}, PostgresSettings: row{"work_mem": row{"value": "4096"}, "server_version": row{"value": "16"}}, SchemaSHA256: "initial"}
	b := runtimeEnvironment{InfrastructureImages: map[string]string{"db": "a"}, ApplicationImages: map[string]string{"content": "new"}, PostgresSettings: row{"work_mem": row{"value": "8192"}, "server_version": row{"value": "16"}}, SchemaSHA256: "optimized"}
	bad, changed, err := runtimeDiff(a, b, nil)
	require.NoError(t, err)
	require.Len(t, bad, 1)
	require.Equal(t, "postgres_settings.work_mem.value", bad[0].Field)
	require.Len(t, changed, 2)
	bad, changed, err = runtimeDiff(a, b, allowSettings("work_mem"))
	require.NoError(t, err)
	require.Empty(t, bad)
	require.Len(t, changed, 3)
	b.InfrastructureImages["db"] = "b"
	bad, _, err = runtimeDiff(a, b, allowSettings("work_mem"))
	require.NoError(t, err)
	require.Equal(t, "infrastructure_images.db", bad[0].Field)
	_, _, err = runtimeDiff(a, b, allowSettings("server_version"))
	require.Error(t, err)
}

func TestHash(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(p, []byte("abc"), 0600))
	got, err := sha(p)
	require.NoError(t, err)
	require.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", got)
}

func TestCompleted(t *testing.T) {
	t.Parallel()
	r := newRunner(t.TempDir())
	p := t.TempDir()
	env := environment{Version: environmentVersion, Workload: row{"profiles": row{"static": row{}}}, Runtime: map[string]runtimeEnvironment{"static": {}}}
	require.NoError(t, writeJSON(filepath.Join(p, "environment.json"), env))
	state := suiteState{Status: "passed"}

	for _, s := range append([]string{"write"}, scenarios...) {
		state.Runs = append(state.Runs, runEntry{Status: "passed", Profile: "static", Scenario: s})
	}

	require.NoError(t, writeJSON(filepath.Join(p, "suite.json"), state))
	_, _, err := r.completed(p)
	require.NoError(t, err)
	state.Runs = state.Runs[:4]
	require.NoError(t, writeJSON(filepath.Join(p, "suite.json"), state))
	_, _, err = r.completed(p)
	require.Error(t, err)
}
