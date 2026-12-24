package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeTargets(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "targets.jsonl")
	require.NoError(t, os.WriteFile(p, []byte(`{"method":"POST","url":"http://127.0.0.1:18082/posts","header":{"Cookie":["__Host-token=test"]},"body":"e30="}`+"\n"), 0600))
	return p
}

func TestWarmContentDependencies(t *testing.T) {
	t.Parallel()
	r := newRunner(t.TempDir())
	calls := 0
	r.client.Transport = httpStub(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/profile/me/statistics/posts", req.URL.Path)
		require.Equal(t, "donations_desc", req.URL.Query().Get("sort"))
		require.Equal(t, "all", req.URL.Query().Get("period"))
		require.Equal(t, "UTC", req.URL.Query().Get("timezone"))
		require.Equal(t, "__Host-token=test", req.Header.Get("Cookie"))
		code := http.StatusServiceUnavailable
		if calls == 2 {
			code = http.StatusOK
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"items":[]}`)), Request: req}, nil
	})
	require.NoError(t, r.warmContentDependencies(t.Context(), fakeTargets(t)))
	require.Equal(t, 2, calls)
}

func TestAuthReadinessRejectsUnauthorized(t *testing.T) {
	t.Parallel()
	r := newRunner(t.TempDir())
	calls := 0
	r.client.Transport = httpStub(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(`{"items":[]}`)), Request: req}, nil
	})
	require.ErrorContains(t, r.warmContentDependencies(t.Context(), fakeTargets(t)), "HTTP 401")
	require.Equal(t, 1, calls)
}
