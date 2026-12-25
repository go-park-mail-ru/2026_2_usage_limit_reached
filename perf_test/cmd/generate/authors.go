package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/brianvoe/gofakeit/v7"
	identitydto "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/jwt"
	"github.com/google/uuid"
)

type authorSession struct {
	id       uuid.UUID
	username string
	cookie   string
	csrf     string
}

type session struct {
	client  *http.Client
	base    string
	cookies map[string]*http.Cookie
	token   string
}

// Secure-cookie передаём вручную только локальному API.
func (s *session) request(ctx context.Context, method, path string, body any) (_ int, _ []byte, err error) {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}

	for _, c := range s.cookies {
		req.AddCookie(c)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", s.token)
	}

	res, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}

	defer func() { err = errors.Join(err, res.Body.Close()) }()

	for _, c := range res.Cookies() {
		if c.Name != jwt.CookieName && c.Name != csrf.ContextCookieName {
			continue
		}

		if c.MaxAge < 0 || c.Value == "" {
			delete(s.cookies, c.Name)
		} else {
			s.cookies[c.Name] = c
		}
	}

	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, err
}

func (s *session) refreshCSRF(ctx context.Context) error {
	status, b, err := s.request(ctx, http.MethodGet, "/csrf", nil)
	if err != nil {
		return err
	}

	var response struct {
		Token string `json:"csrf_token"`
	}
	if status != http.StatusOK {
		return fmt.Errorf("GET /csrf: HTTP %d", status)
	}

	if err := json.Unmarshal(b, &response); err != nil || response.Token == "" {
		return fmt.Errorf("GET /csrf: invalid token response")
	}

	s.token = response.Token
	return nil
}

func makeAuthor(seed uint64, i int) identitydto.RegistrationRequest {
	s := seed + uint64(i) + 1
	if s == 0 {
		s = 1
	}

	fake := gofakeit.New(s)
	name := "perf_" + strconv.FormatUint(seed, 36) + "_" + strconv.Itoa(i)
	nickname := []rune(fake.Name())
	if len(nickname) > 64 {
		nickname = nickname[:64]
	}

	return identitydto.RegistrationRequest{
		Username: name,
		Email:    name + "@example.test", // не генерируем адреса реальных людей
		Nickname: string(nickname),
		Password: "perf-test-only-" + strconv.FormatUint(seed, 36),
	}
}

func seedAuthors(ctx context.Context, client *http.Client, base string, seed uint64, count int) ([]authorSession, error) {
	authors := make([]authorSession, 0, count)

	for i := 0; i < count; i++ {
		a, err := seedAuthor(ctx, client, base, makeAuthor(seed, i))
		if err != nil {
			return nil, fmt.Errorf("author %d: %w", i, err)
		}

		authors = append(authors, a)
	}

	return authors, nil
}

func seedAuthor(ctx context.Context, client *http.Client, base string, user identitydto.RegistrationRequest) (authorSession, error) {
	s := session{client: client, base: base, cookies: make(map[string]*http.Cookie)}
	if err := s.refreshCSRF(ctx); err != nil {
		return authorSession{}, err
	}

	status, _, err := s.request(ctx, http.MethodPost, "/signup", user)
	if err != nil {
		return authorSession{}, err
	}

	if status == http.StatusConflict {
		if err := s.refreshCSRF(ctx); err != nil {
			return authorSession{}, err
		}

		status, _, err = s.request(ctx, http.MethodPost, "/login",
			identitydto.LoginRequest{Login: user.Username, Password: user.Password})
		if err != nil {
			return authorSession{}, err
		}
	}

	if status != http.StatusOK {
		return authorSession{}, fmt.Errorf("signup/login: HTTP %d", status)
	}

	c, ok := s.cookies[jwt.CookieName]
	if !ok {
		return authorSession{}, fmt.Errorf("signup/login: missing auth cookie")
	}

	// После входа нужен CSRF для нового JWT.
	if err := s.refreshCSRF(ctx); err != nil {
		return authorSession{}, err
	}

	category := "Технологии"
	status, b, err := s.request(ctx, http.MethodPost, "/authors", identitydto.AuthorCreateRequest{
		Bio: "Тестовый автор " + user.Nickname, Category: &category,
	})
	if err != nil {
		return authorSession{}, err
	}

	if status != http.StatusOK {
		return authorSession{}, fmt.Errorf("POST /authors: HTTP %d", status)
	}

	var a identitydto.AuthorMeResponse
	if err := json.Unmarshal(b, &a); err != nil || a.ID == uuid.Nil || a.Username != user.Username {
		return authorSession{}, fmt.Errorf("POST /authors: invalid author response")
	}

	return authorSession{id: a.ID, username: a.Username, cookie: c.Name + "=" + c.Value, csrf: s.token}, nil
}
