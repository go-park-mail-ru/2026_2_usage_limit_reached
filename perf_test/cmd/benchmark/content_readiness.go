package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

func targetCookie(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var target struct {
		Method string
		URL    string
		Header http.Header
	}
	if err = json.NewDecoder(f).Decode(&target); err != nil {
		return "", err
	}

	if target.Method != http.MethodPost || target.URL != content+"/posts" {
		return "", fmt.Errorf("unexpected target while checking Content")
	}

	cookie := target.Header.Get("Cookie")
	if cookie == "" {
		return "", fmt.Errorf("generated target has no auth cookie")
	}
	return cookie, nil
}

func (r *runner) warmContentDependencies(ctx context.Context, targets string) error {
	cookie, err := targetCookie(targets)
	if err != nil {
		return err
	}

	fmt.Println("Warming Content connections to Identity and Monetization (before measurement)")
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	last := ""

	for {
		req, err := http.NewRequestWithContext(wait, http.MethodGet, content+"/profile/me/statistics/posts?period=all&sort=donations_desc&timezone=UTC", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Cookie", cookie)

		res, err := r.client.Do(req)
		if err == nil {
			status := res.StatusCode
			if status == http.StatusOK {
				var page struct {
					Items []json.RawMessage `json:"items"`
				}
				err = json.NewDecoder(res.Body).Decode(&page)
				res.Body.Close()
				if err != nil || page.Items == nil {
					return fmt.Errorf("Content readiness: invalid statistics response")
				}
				fmt.Println("Content connections ready")
				return nil
			}

			res.Body.Close()
			err = fmt.Errorf("Content readiness: HTTP %d", status)
			if status != http.StatusServiceUnavailable && status != http.StatusInternalServerError {
				return err
			}
		}

		if err.Error() != last {
			last = err.Error()
			fmt.Println(last)
		}

		if sleep(wait, 2*time.Second) != nil {
			return fmt.Errorf("Content connections not ready: %w", err)
		}
	}
}
