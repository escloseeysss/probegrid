package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

const bodyLimit = 64 << 10

type result struct {
	Name       string `json:"name"`
	Status     int    `json:"status"`
	Expected   int    `json:"expected"`
	DurationMS int64  `json:"duration_ms"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
}

func runChecks(ctx context.Context, checks []check, workers int, timeout time.Duration) []result {
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	results := make([]result, len(checks))
	jobs := make(chan int)
	var group sync.WaitGroup
	for range min(workers, len(checks)) {
		group.Go(func() {
			for i := range jobs {
				results[i] = probe(ctx, client, checks[i], timeout)
			}
		})
	}
	for i := range checks {
		jobs <- i
	}
	close(jobs)
	group.Wait()
	return results
}

func probe(parent context.Context, client *http.Client, c check, timeout time.Duration) (out result) {
	if c.Timeout > 0 {
		timeout = c.Timeout
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	out = result{Name: c.Name, Expected: c.Expect}
	defer func() {
		out.DurationMS = time.Since(start).Milliseconds()
		out.OK = out.Error == ""
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		out.Error = "invalid request"
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		out.Error = failure(ctx, err, "request failed")
		return
	}
	defer resp.Body.Close()
	out.Status = resp.StatusCode
	if out.Status != c.Expect {
		out.Error = "unexpected status"
		return
	}
	if c.Contains != "" {
		body, err := io.ReadAll(io.LimitReader(resp.Body, bodyLimit))
		if err != nil {
			out.Error = failure(ctx, err, "body read failed")
		} else if !bytes.Contains(body, []byte(c.Contains)) {
			out.Error = "text missing"
		}
	}
	return
}

// Raw network errors can include the entire URL, including its query string.
func failure(ctx context.Context, err error, fallback string) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded), ctx.Err() == context.DeadlineExceeded:
		return "timeout"
	case errors.Is(err, context.Canceled), ctx.Err() == context.Canceled:
		return "canceled"
	default:
		return fallback
	}
}
