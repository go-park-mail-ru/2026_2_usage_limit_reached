package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

type options struct {
	identity, content, output string
	authors, posts, offset    int
	seed                      uint64
}

func main() {
	var o options
	flag.StringVar(&o.identity, "identity", "http://127.0.0.1:18081", "Identity test API base URL")
	flag.StringVar(&o.content, "content", "http://127.0.0.1:18082", "Content test API base URL")
	flag.StringVar(&o.output, "out", "perf_test/targets/posts.jsonl", "Vegeta JSON targets")
	flag.IntVar(&o.authors, "authors", 0, "number of authors")
	flag.IntVar(&o.posts, "posts", 0, "number of post requests")
	flag.IntVar(&o.offset, "offset", 0, "starting post number for separate batches")
	flag.Uint64Var(&o.seed, "seed", 0, "deterministic data seed (nonzero)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func localBase(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" ||
		u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("expected a local HTTP(S) base URL without a path")
	}

	host := u.Hostname()
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("API must be on loopback; run on the test machine")
	}

	return strings.TrimRight(raw, "/"), nil
}

func run(ctx context.Context, o options) error {
	if o.authors < 1 || o.authors > 10000 || o.posts < 1 || o.offset < 0 ||
		o.posts > int(^uint(0)>>1)-o.offset || o.seed == 0 || o.output == "" {
		return errors.New("invalid authors, posts, offset, seed or output")
	}

	identity, err := localBase(o.identity)
	if err != nil {
		return fmt.Errorf("identity: %w", err)
	}

	content, err := localBase(o.content)
	if err != nil {
		return fmt.Errorf("content: %w", err)
	}

	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	authors, err := seedAuthors(ctx, client, identity, o.seed, o.authors)
	if err != nil {
		return err
	}

	err = saveTargets(o.output, func(w io.Writer) error {
		return generateTargets(ctx, w, content, authors, o.seed, o.offset, o.posts)
	})
	if err != nil {
		return err
	}

	fmt.Printf("Авторы: %d; запросы: %d; файл: %s\n", len(authors), o.posts, o.output)
	return nil
}

// Targets содержат токены, поэтому файл создаём атомарно с mode 0600.
func saveTargets(path string, write func(io.Writer) error) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}

	f, err := os.CreateTemp(filepath.Dir(path), ".targets-*.jsonl")
	if err != nil {
		return err
	}

	defer func() {
		if removeErr := os.Remove(f.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()

	if err := write(f); err != nil {
		return errors.Join(err, f.Close())
	}

	if err := f.Close(); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}

type target struct {
	Method string      `json:"method"`
	URL    string      `json:"url"`
	Header http.Header `json:"header"`
	Body   []byte      `json:"body"` // encoding/json кодирует []byte в base64 — формат Vegeta.
}

func generateTargets(ctx context.Context, w io.Writer, base string, authors []authorSession, seed uint64, offset, count int) error {
	if len(authors) == 0 {
		return errors.New("no authors")
	}

	enc := json.NewEncoder(w)

	for i := offset; i < offset+count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		p := makePost(seed, i)
		body, err := json.Marshal(p)
		if err != nil {
			return err
		}

		a := authors[i%len(authors)]
		if err := enc.Encode(target{
			Method: http.MethodPost, URL: base + "/posts",
			Header: http.Header{
				"Content-Type": {"application/json"},
				"Cookie":       {a.cookie},
				"X-Csrf-Token": {a.csrf},
			},
			Body: body,
		}); err != nil {
			return err
		}
	}

	return nil
}
