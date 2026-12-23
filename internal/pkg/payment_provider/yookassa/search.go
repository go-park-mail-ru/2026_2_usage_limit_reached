package yookassa

import (
	"context"
	"errors"
	"net/http"
	"time"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	"github.com/google/uuid"
)

type SearchCursor struct {
	Account string
	Until   time.Time
	Cursor  string
	Match   string
}

type SearchStore interface {
	LoadSearch(ctx context.Context, resource string, id uuid.UUID) (*SearchCursor, error)
	SaveSearch(ctx context.Context, resource string, id uuid.UUID, old, next *SearchCursor) error
}

func findObject[T any](ctx context.Context, c *Client, resource string, id uuid.UUID, limit int,
	page func(context.Context, time.Time, string) ([]string, string, error),
	resolve func(context.Context, string) (*T, error),
) (*T, error) {
	if limit <= 0 {
		return nil, errors.New("invalid search page limit")
	}
	if timeout := c.httpClient.Timeout; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var old *SearchCursor
	var err error
	if c.search != nil {
		old, err = c.search.LoadSearch(ctx, resource, id)
		if err != nil {
			return nil, err
		}
	}
	state := SearchCursor{Account: c.shopID, Until: time.Now().UTC()}
	if old != nil && old.Account == c.shopID {
		state = *old
	}
	save := func(next *SearchCursor) error {
		if c.search == nil {
			return nil
		}
		return c.search.SaveSearch(ctx, resource, id, old, next)
	}
	seen := map[string]bool{state.Cursor: true}
	for range limit {
		matches, next, err := page(ctx, state.Until, state.Cursor)
		if err != nil {
			var apiErr *APIError
			if state.Cursor != "" && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest && apiErr.Parameter == "cursor" {
				return nil, errors.Join(err, save(nil))
			}
			return nil, err
		}
		for _, match := range matches {
			if match == "" || (state.Match != "" && state.Match != match) {
				return nil, errors.New("ambiguous YooKassa search result")
			}
			state.Match = match
		}
		if next == "" {
			result, err := resolve(ctx, state.Match)
			if err != nil {
				return nil, err
			}
			if old != nil {
				if err := save(nil); err != nil {
					return nil, err
				}
			}
			return result, nil
		}
		if seen[next] {
			return nil, errors.New("repeated YooKassa search cursor")
		}
		seen[next] = true
		state.Cursor = next
		checkpoint := state
		if err := save(&checkpoint); err != nil {
			return nil, err
		}
		old = &checkpoint
	}
	return nil, paymentprovider.ErrSearchInProgress
}
