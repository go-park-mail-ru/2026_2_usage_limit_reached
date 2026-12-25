package loadtest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
)

type Step struct {
	Rate   int
	Amount int
}

type Summary struct {
	RequestedRPS   int            `json:"requested_rps"`
	Planned        int            `json:"planned"`
	Unit           string         `json:"unit"`
	RequestCount   int            `json:"request_count"`
	Successful     int            `json:"successful"`
	ErrorFraction  float64        `json:"error_fraction"`
	StatusCodes    map[string]int `json:"status_codes"`
	Errors         map[string]int `json:"errors"`
	EOFResults     int            `json:"eof_results"`
	ElapsedSeconds float64        `json:"elapsed_seconds"`
	ActualRPS      float64        `json:"actual_rps"`
	SuccessfulRPS  float64        `json:"successful_rps"`
	P50MS          float64        `json:"p50_ms"`
	P95MS          float64        `json:"p95_ms"`
	P99MS          float64        `json:"p99_ms"`
	Started        float64        `json:"started"`
	Ended          float64        `json:"ended"`
}

func Timestamp(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, append(data, '\n'), 0600)
}

func execute(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", bin, args[0], err)
	}

	return nil
}

func Attack(ctx context.Context, bin, targets, folder string, step Step, write bool, workers int) (Summary, []string, error) {
	s := Summary{RequestedRPS: step.Rate, Planned: step.Amount, Unit: "seconds", StatusCodes: map[string]int{}, Errors: map[string]int{}}
	raw := filepath.Join(folder, "attack.bin")
	decoded := filepath.Join(folder, "decoded.jsonl")
	cleaned := filepath.Join(folder, "requests.jsonl")
	args := []string{
		"attack",
		"-format=json",
		"-targets", targets,
		"-output", raw,
		"-rate", fmt.Sprintf("%d/1s", step.Rate),
		"-redirects=-1",
		"-timeout=10s",
		"-workers=1",
		fmt.Sprintf("-max-workers=%d", workers),
	}
	if write {
		s.Unit = "posts"
		args = append(args, "-max-body=512", "-duration=0", "-lazy")
	} else {
		args = append(args, "-max-body=0", fmt.Sprintf("-duration=%ds", step.Amount))
	}

	start := time.Now()
	s.Started = Timestamp(start)
	if err := execute(ctx, bin, args...); err != nil {
		return s, nil, err
	}

	s.Ended = Timestamp(time.Now())
	s.ElapsedSeconds = time.Since(start).Seconds()
	if err := execute(ctx, bin, "encode", "-to=json", "-output", decoded, raw); err != nil {
		return s, nil, err
	}

	ids, err := filterResults(decoded, cleaned, write, &s)
	if err != nil {
		return s, nil, err
	}

	if err = os.Remove(decoded); err != nil {
		return s, nil, err
	}

	if s.RequestCount == 0 {
		return s, nil, fmt.Errorf("no HTTP results from Vegeta")
	}

	cmd := exec.CommandContext(ctx, bin, "report", "-type=json", cleaned)
	cmd.Stderr = os.Stderr
	report, err := cmd.Output()
	if err != nil {
		return s, nil, fmt.Errorf("vegeta report: %w", err)
	}

	var v struct {
		Latencies map[string]float64 `json:"latencies"`
	}
	if err = json.Unmarshal(report, &v); err != nil {
		return s, nil, err
	}

	if err = os.WriteFile(filepath.Join(folder, "vegeta.json"), report, 0600); err != nil {
		return s, nil, err
	}

	s.P50MS = v.Latencies["50th"] / 1e6
	s.P95MS = v.Latencies["95th"] / 1e6
	s.P99MS = v.Latencies["99th"] / 1e6
	s.ErrorFraction = float64(s.RequestCount-s.Successful) / float64(s.RequestCount)
	s.ActualRPS = float64(s.RequestCount) / s.ElapsedSeconds
	s.SuccessfulRPS = float64(s.Successful) / s.ElapsedSeconds
	return s, ids, WriteJSON(filepath.Join(folder, "summary.json"), s)
}

func filterResults(decoded, cleaned string, write bool, s *Summary) (ids []string, err error) {
	in, err := os.Open(decoded)
	if err != nil {
		return nil, err
	}

	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.OpenFile(cleaned, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return nil, err
	}

	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scan.Scan() {
		var row struct {
			Code  int    `json:"code"`
			Error string `json:"error"`
			Body  []byte `json:"body"`
		}
		if err = json.Unmarshal(scan.Bytes(), &row); err != nil {
			return nil, err
		}

		if write && row.Code == 0 && row.Error == "no targets to attack" {
			s.EOFResults++
			continue
		}

		if _, err = fmt.Fprintln(out, scan.Text()); err != nil {
			return nil, err
		}

		s.RequestCount++
		s.StatusCodes[strconv.Itoa(row.Code)]++
		if row.Error != "" {
			s.Errors[row.Error]++
			continue
		}

		if row.Code != 200 {
			continue
		}

		if write {
			var post struct {
				ID uuid.UUID `json:"id"`
			}
			if err := json.Unmarshal(row.Body, &post); err != nil || post.ID == uuid.Nil {
				s.Errors["invalid post response"]++
				continue
			}

			ids = append(ids, post.ID.String())
		}

		s.Successful++
	}

	return ids, scan.Err()
}
