package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	contenthttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	contentdto "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/repository"
	contentuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	identityhttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/http"
	identityrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/repository"
	identityuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/usecase"
	monetizationrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/repository"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/jwt"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Вместо gRPC используем реальный репозиторий Monetization.
type localMonetization struct {
	contentuc.MonetizationClient
	repo *monetizationrepo.MonetizationRepository
}

func (m localMonetization) ResolvePublicationAudience(ctx context.Context, req publication.ResolvePublicationAudienceRequest, handle func([]publication.AudienceRecipient) error) error {
	return m.repo.ResolvePublicationAudience(ctx, req.AuthorID, req.PublishedAt, req.RequiredTierID, handle)
}

func (m localMonetization) RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error {
	return m.repo.RegisterAuthorPost(ctx, authorID, postID)
}

func TestPostgreSQLIntegration(t *testing.T) {
	t.Parallel()
	testPostgreSQLIntegration(t, nil)
}

func TestVegetaIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	bin := os.Getenv("PERF_TEST_VEGETA")
	if bin == "" {
		t.Skip("set PERF_TEST_VEGETA or run make test-integration")
	}

	t.Parallel()
	testPostgreSQLIntegration(t, func(t *testing.T, data []byte) { testVegeta(t, bin, data) })
}

func testPostgreSQLIntegration(t *testing.T, attack func(*testing.T, []byte)) {
	t.Helper()
	pool := newTestDatabase(t)

	db := &postgres.DBClient{Pool: pool}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	v, err := validator.NewValidator(validator.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	jwtCfg := jwt.DefaultConfig()
	jwtCfg.Secret = "integration-test-only-jwt-secret"
	tokens, err := jwt.NewJWTManager(jwtCfg)
	if err != nil {
		t.Fatal(err)
	}

	csrfCfg := csrf.DefaultConfig()
	csrfCfg.Secret = "integration-test-only-csrf-secret"
	cm := csrf.NewManager(csrfCfg)
	id := identityuc.New(identityrepo.NewRepository(db, logger), tokens, nil, "", nil, logger)
	auth := identityhttp.NewAuthHandler(id, v, logger)
	author := identityhttp.NewAuthorHandler(id, v, logger)
	csrfHandler := identityhttp.NewCSRFHandler(cm, logger)
	public := func(h http.HandlerFunc) http.Handler {
		return middleware.OptionalAuthMiddleware(id)(middleware.CSRFMiddleware(cm)(h))
	}
	private := func(h http.HandlerFunc) http.Handler {
		return middleware.AuthMiddleware(id)(middleware.CSRFMiddleware(cm)(h))
	}
	identity := http.NewServeMux()
	identity.Handle("GET /csrf", public(csrfHandler.GetToken))
	identity.Handle("POST /signup", public(auth.Register))
	identity.Handle("POST /login", public(auth.Login))
	identity.Handle("POST /authors", private(author.BecomeAuthor))
	is := httptest.NewServer(identity)
	defer is.Close()

	repo := contentrepo.NewRepository(db, logger)
	mon := localMonetization{repo: monetizationrepo.NewMonetizationRepository(db, logger, 300)}
	s, err := sanitizer.NewSanitizer(sanitizer.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	uc := contentuc.New(repo, nil, mon, s, v, v.MediaLimits(), nil, logger)
	content := http.NewServeMux()
	content.Handle("POST /posts", private(contenthttp.NewPostHandler(uc, v, logger, "").NewPost))
	cs := httptest.NewServer(content)
	defer cs.Close()

	authors, err := seedAuthors(t.Context(), is.Client(), is.URL, 42, 3)
	if err != nil {
		t.Fatal(err)
	}

	again, err := seedAuthors(t.Context(), is.Client(), is.URL, 42, 3)
	if err != nil {
		t.Fatal(err)
	}

	for i, a := range authors {
		if a.id != again[i].id {
			t.Fatal("duplicate author on rerun")
		}
	}

	var targets bytes.Buffer
	if err := generateTargets(t.Context(), &targets, cs.URL, again, 42, 0, 12); err != nil {
		t.Fatal(err)
	}

	if attack != nil {
		attack(t, targets.Bytes())
	} else {
		dec := json.NewDecoder(&targets)

		for i := 0; i < 12; i++ {
			var tgt target
			if err := dec.Decode(&tgt); err != nil {
				t.Fatal(err)
			}

			req, err := http.NewRequestWithContext(t.Context(), tgt.Method, tgt.URL, bytes.NewReader(tgt.Body))
			if err != nil {
				t.Fatal(err)
			}

			req.Header = tgt.Header
			res, err := cs.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}

			b, err := io.ReadAll(res.Body)
			err = errors.Join(err, res.Body.Close())
			if err != nil || res.StatusCode != 200 {
				t.Fatalf("post %d HTTP %d: %s (%v)", i, res.StatusCode, b, err)
			}

			var result contentdto.CreatePostResponse
			if err := json.Unmarshal(b, &result); err != nil || result.ID == uuid.Nil {
				t.Fatalf("bad post result: %s", b)
			}
		}
	}

	var a, p, registered, outbox, search int
	err = pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM author), (SELECT count(*) FROM post WHERE status='published'), (SELECT count(*) FROM author_post), (SELECT count(*) FROM content_event_outbox), (SELECT count(*) FROM post WHERE search_text <> '')`).Scan(&a, &p, &registered, &outbox, &search)
	if err != nil {
		t.Fatal(err)
	}

	if a != 3 || p != 12 || registered != 12 || outbox != 12 || search != 12 {
		t.Fatalf("authors=%d posts=%d author_post=%d outbox=%d searchable=%d", a, p, registered, outbox, search)
	}

	for _, tc := range []struct {
		term string
		want int
	}{{commonTerm, 2}, {rareTerm, 1}, {titleTerm, 1}, {"perfnonexistent", 0}} {
		hits, err := repo.GetNewPosts(t.Context(), nil, nil, 20, contentdto.FeedFilters{Query: tc.term})
		if err != nil || len(hits) != tc.want {
			t.Fatalf("search %s: hits=%d want=%d error=%v", tc.term, len(hits), tc.want, err)
		}
	}

	t.Logf("authors=%d posts=%d author_post=%d outbox=%d searchable=%d; all search counts correct", a, p, registered, outbox, search)
}

// EOF в lazy-режиме не является HTTP-запросом.
func testVegeta(t *testing.T, bin string, targets []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "posts.jsonl")
	result := filepath.Join(dir, "result.bin")
	if err := os.WriteFile(path, targets, 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(ctx, bin, "attack", "-format=json", "-lazy", "-targets="+path,
		"-rate=100/1s", "-workers=1", "-max-workers=1", "-duration=0", "-output="+result)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("vegeta attack: %v: %s", err, b)
	}

	b, err := exec.CommandContext(ctx, bin, "encode", "-to=json", result).Output()
	if err != nil {
		t.Fatal(err)
	}

	dec := json.NewDecoder(bytes.NewReader(b))
	successes, eof := 0, 0

	for {
		var r struct {
			Code  int    `json:"code"`
			Error string `json:"error"`
			Body  []byte `json:"body"`
		}
		if err := dec.Decode(&r); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}

		switch {
		case r.Code == 200:
			var response contentdto.CreatePostResponse
			if err := json.Unmarshal(r.Body, &response); err != nil || response.ID == uuid.Nil {
				t.Fatalf("invalid result %s", r.Body)
			}
			successes++
		case r.Code == 0 && r.Error == "no targets to attack":
			eof++
		default:
			t.Fatalf("Vegeta HTTP %d: %s %s", r.Code, r.Error, r.Body)
		}
	}

	if successes != 12 {
		t.Fatalf("successes=%d EOF=%d", successes, eof)
	}

	t.Logf("Vegeta: %d HTTP 200 responses, %d end-of-targets result", successes, eof)
}

func TestBenchmarkCLIIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	bin := os.Getenv("PERF_TEST_VEGETA")
	if bin == "" {
		t.Skip("set PERF_TEST_VEGETA or run make test-integration")
	}

	t.Parallel()
	testPostgreSQLIntegration(t, func(t *testing.T, data []byte) {
		lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
		require.Len(t, lines, 12)
		ids := map[string]bool{}

		for i, rate := range []int{30, 60} {
			folder := t.TempDir()
			target := filepath.Join(folder, "targets.jsonl")
			require.NoError(t, os.WriteFile(target, append(bytes.Join(lines[i*6:(i+1)*6], []byte("\n")), '\n'), 0600))
			s, returned, err := loadtest.Attack(t.Context(), bin, target, folder, loadtest.Step{Rate: rate, Amount: 6}, true, 8)
			require.NoError(t, err)
			require.Equal(t, 6, s.RequestCount)
			require.Equal(t, 6, s.Successful)

			for _, id := range returned {
				require.False(t, ids[id])
				ids[id] = true
			}
		}

		require.Len(t, ids, 12)
	})
}
