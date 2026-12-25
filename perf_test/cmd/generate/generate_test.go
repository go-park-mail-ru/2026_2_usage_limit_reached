package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contentdto "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
)

func TestGeneratedData(t *testing.T) {
	v, err := validator.NewValidator(validator.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]bool{}

	for i := 0; i < 100; i++ {
		a := makeAuthor(42, i)
		if a != makeAuthor(42, i) || names[a.Username] || a.Validate(v) != nil {
			t.Fatalf("invalid or duplicate author %d", i)
		}

		names[a.Username] = true
	}

	for i := 0; i < 1000; i++ {
		p := makePost(42, i)
		if p != makePost(42, i) {
			t.Fatal("data is not deterministic")
		}

		dto := contentdto.PostRequest{Title: p.Title, Body: p.Body, Status: p.Status}
		if err := dto.Validate(v); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
}

func TestTargetsCountAndDistribution(t *testing.T) {
	authors := []authorSession{{cookie: "__Host-token=one", csrf: "a"}, {cookie: "__Host-token=two", csrf: "b"}}
	path := filepath.Join(t.TempDir(), "posts.jsonl")
	const count = 100000
	if err := saveTargets(path, func(w io.Writer) error {
		return generateTargets(t.Context(), w, "http://127.0.0.1:18082", authors, 42, 0, count)
	}); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	dec := json.NewDecoder(f)
	v, err := validator.NewValidator(validator.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	common, rare, title := 0, 0, 0

	for i := 0; i < count; i++ {
		var req target
		if err := dec.Decode(&req); err != nil {
			t.Fatalf("target %d: %v", i, err)
		}

		a := authors[i%len(authors)]
		if req.Method != "POST" || req.URL != "http://127.0.0.1:18082/posts" ||
			req.Header.Get("Cookie") != a.cookie || req.Header.Get("X-Csrf-Token") != a.csrf {
			t.Fatalf("bad target %d", i)
		}

		var p post
		if err := json.Unmarshal(req.Body, &p); err != nil || !strings.HasPrefix(p.Title, fmt.Sprintf("perf-42-%d:", i)) || p.Status != "published" {
			t.Fatalf("bad post %d: %v", i, err)
		}

		if err := (contentdto.PostRequest{Title: p.Title, Body: p.Body, Status: p.Status}).Validate(v); err != nil {
			t.Fatalf("invalid post %d: %v", i, err)
		}

		if strings.Contains(p.Body, commonTerm) {
			common++
		}

		if strings.Contains(p.Body, rareTerm) {
			rare++
		}

		if strings.Contains(p.Title, titleTerm) {
			title++
		}
	}

	if err := dec.Decode(new(target)); err != io.EOF {
		t.Fatalf("extra targets: %v", err)
	}

	if common != 10000 || rare != 100 || title != 5000 {
		t.Fatalf("common=%d rare=%d title=%d", common, rare, title)
	}

	t.Logf("%d targets, common=%d rare=%d title=%d", count, common, rare, title)
}

func TestOffsetReproducible(t *testing.T) {
	a := []authorSession{{cookie: "one", csrf: "a"}, {cookie: "two", csrf: "b"}}
	var full, part bytes.Buffer
	if err := generateTargets(t.Context(), &full, "http://localhost:18082", a, 42, 0, 20); err != nil {
		t.Fatal(err)
	}

	if err := generateTargets(t.Context(), &part, "http://localhost:18082", a, 42, 10, 10); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(bytes.Join(bytes.Split(full.Bytes(), []byte("\n"))[10:], []byte("\n")), part.Bytes()) {
		t.Fatal("batch differs from full dataset")
	}
}

func TestLocalOnly(t *testing.T) {
	for _, raw := range []string{"https://example.com", "http://127.0.0.1@evil.test", "http://localhost/api", "http://192.168.1.1"} {
		if _, err := localBase(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}

	for _, raw := range []string{"http://127.0.0.1:18082", "http://localhost:18082", "http://[::1]:18082"} {
		if _, err := localBase(raw); err != nil {
			t.Errorf("rejected %s: %v", raw, err)
		}
	}
}

func TestSaveTargetsAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "posts.jsonl")
	if err := saveTargets(path, func(w io.Writer) error {
		_, err := io.WriteString(w, "old")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	writeErr := errors.New("generation interrupted")
	err := saveTargets(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, "partial"); err != nil {
			return err
		}

		return writeErr
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("got %v, want %v", err, writeErr)
	}

	b, err := os.ReadFile(path)
	if err != nil || string(b) != "old" {
		t.Fatalf("old target file changed: %q, %v", b, err)
	}

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("partial file remains: %v, %v", files, err)
	}
}
