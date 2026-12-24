package loadtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAttack(t *testing.T) {
	bin := os.Getenv("PERF_TEST_VEGETA")
	if bin == "" {
		t.Skip("set PERF_TEST_VEGETA")
	}

	t.Parallel()
	seen := map[int]int{}
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var body struct{ Number int }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(400)
				return
			}

			mu.Lock()
			seen[body.Number]++
			mu.Unlock()
			if body.Number == 2 {
				w.WriteHeader(503)
			}

			_ = json.NewEncoder(w).Encode(map[string]string{"id": uuid.NewString()})
			return
		}

		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	folder := t.TempDir()
	targets := filepath.Join(folder, "targets.jsonl")
	file, err := os.Create(targets)
	require.NoError(t, err)
	enc := json.NewEncoder(file)

	for i := 0; i < 12; i++ {
		require.NoError(t, enc.Encode(map[string]any{"method": "POST", "url": server.URL, "body": []byte(fmt.Sprintf(`{"number":%d}`, i))}))
	}

	require.NoError(t, file.Close())
	write := filepath.Join(folder, "write")
	require.NoError(t, os.Mkdir(write, 0700))
	s, ids, err := Attack(t.Context(), bin, targets, write, Step{Rate: 50, Amount: 12}, true, 8)
	require.NoError(t, err)
	require.Equal(t, 12, s.RequestCount)
	require.Equal(t, 11, s.Successful)
	require.Equal(t, map[string]int{"200": 11, "503": 1}, s.StatusCodes)
	require.Len(t, ids, 11)
	require.Positive(t, s.P95MS)
	mu.Lock()
	require.Len(t, seen, 12)

	for n := range 12 {
		require.Equal(t, 1, seen[n])
	}

	mu.Unlock()
	raw, err := json.Marshal(map[string]string{"method": "GET", "url": server.URL})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(targets, append(raw, '\n'), 0600))
	read := filepath.Join(folder, "read")
	require.NoError(t, os.Mkdir(read, 0700))
	s, ids, err = Attack(t.Context(), bin, targets, read, Step{Rate: 10, Amount: 1}, false, 8)
	require.NoError(t, err)
	require.Positive(t, s.RequestCount)
	require.Equal(t, s.RequestCount, s.Successful)
	require.Empty(t, ids)
}
