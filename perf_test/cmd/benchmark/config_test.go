package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const configFixtureYAML = `data:
  authors: 8
  posts: 40
  seed: 3
load:
  mode: both
  rate: 10
  read_duration: 20s
  max_workers: 32
  settle: 15s
  dynamic:
    write:
      - {rps: 10, posts: 10}
      - {rps: 20, posts: 30}
    read:
      - {rps: 10, duration: 10s}
      - {rps: 20, duration: 15s}
`

func writeTestConfig(t *testing.T, data string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(data), 0600))

	return path
}

func TestDefaultConfig(t *testing.T) {
	t.Parallel()

	o, err := flags("benchmark", nil)
	require.NoError(t, err)
	require.Equal(t, 100000, o.Posts)
	require.Equal(t, 100, o.Authors)
	require.Equal(t, 42, o.Seed)
	require.Equal(t, 60, o.Seconds)
	require.Equal(t, 15, o.Settle)

	plan, err := profiles(o)
	require.NoError(t, err)
	require.Equal(t, "50:25000,100:25000,200:25000,400:25000", profileString(plan[1].Write))
}

func TestConfigOverrides(t *testing.T) {
	t.Parallel()

	path := writeTestConfig(t, configFixtureYAML)
	o, err := flags("benchmark", []string{"--config", path, "--rate", "15", "--authors", "4", "--seconds", "30"})
	require.NoError(t, err)
	require.Equal(t, 15, o.Rate)
	require.Equal(t, 4, o.Authors)
	require.Equal(t, 30, o.Seconds)
	require.Equal(t, 40, o.Posts)
	require.Equal(t, 3, o.Seed)

	plan, err := profiles(o)
	require.NoError(t, err)
	require.Equal(t, "15:40", profileString(plan[0].Write))
	require.Equal(t, "10:10,20:30", profileString(plan[1].Write))
	require.Equal(t, "10:10,20:15", profileString(plan[1].Read))
}

func TestConfigCanOverrideDynamic(t *testing.T) {
	t.Parallel()

	path := writeTestConfig(t, configFixtureYAML)
	o, err := flags("benchmark", []string{"--config", path, "--rate", "20", "--write-profile", "", "--read-profile", ""})
	require.NoError(t, err)

	plan, err := profiles(o)
	require.NoError(t, err)
	require.Equal(t, "10:10,20:10,40:10,80:10", profileString(plan[1].Write))
}

func TestConfigRejectsReset(t *testing.T) {
	t.Parallel()

	path := writeTestConfig(t, configFixtureYAML+"reset: true\n")
	_, err := flags("benchmark", []string{"--config", path})
	require.Error(t, err)
}

func TestInvalidWorkloadConfig(t *testing.T) {
	t.Parallel()

	path := writeTestConfig(t, "data: {authors: 0, posts: 1, seed: 1}\nload: {mode: static, rate: 1, read_duration: 1ms, max_workers: 1, settle: 15s}\n")
	_, err := flags("benchmark", []string{"--config", path})
	require.Error(t, err)

	_, err = flags("benchmark", []string{"--config", path, "--seconds", "30"})
	require.Error(t, err)
}

func TestStopDoesNotNeedConfig(t *testing.T) {
	t.Parallel()

	o, err := flags("stop", []string{"--config", filepath.Join(t.TempDir(), "never-existed.yaml")})
	require.NoError(t, err)
	require.False(t, o.Reset)
}
