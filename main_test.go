package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	var out, stderr bytes.Buffer
	exit := run(t.Context(), []string{"-demo"}, nil, &out, &stderr)
	if exit != 0 || !strings.Contains(out.String(), "3/3 checks passed") {
		t.Fatalf("exit %d, stdout %q, stderr %q", exit, out.String(), stderr.String())
	}
}

func TestInvalidInput(t *testing.T) {
	for _, raw := range []string{
		`[]`,
		`[{"name":"a","url":"https://example.test","expct":200}]`,
		`[{"name":"a","url":"https://example.test"}] {}`,
		`[{"name":"a","url":"https://example.test"},{"name":"a","url":"http://example.test"}]`,
		`[{"name":"a","url":"http://user:pass@example.test"}]`,
		`[{"name":"a","url":"file:///tmp/x"}]`,
		`[{"name":"a","url":"https://example.test/#top"}]`,
		`[{"name":"a","url":"http://:8000"}]`,
		`[{"name":"a\n","url":"http://example.test"}]`,
		`[{"name":"a","url":"http://example.test","expect":0}]`,
		`[{"name":"a","url":"http://example.test","expect":600}]`,
	} {
		if _, err := readChecks(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, args := range [][]string{nil, {"-workers", "0", "-"}, {"-workers", "65", "-"}, {"-timeout", "0", "-"}, {"-demo", "file"}, {"-"}} {
		var out, stderr bytes.Buffer
		if exit := run(t.Context(), args, strings.NewReader("[]"), &out, &stderr); exit != 2 || out.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, exit, out.String(), stderr.String())
		}
	}
}

func TestJSONReport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.Redirect(w, r, "/home", http.StatusFound)
			return
		}
		io.WriteString(w, "service healthy")
	}))
	defer server.Close()
	input := fmt.Sprintf(`[
		{"name":"api","url":"%[1]s?token=private","contains":"healthy"},
		{"name":"auth","url":"%[1]s/login","expect":302},
		{"name":"bad-status","url":"%[1]s","expect":204},
		{"name":"bad-body","url":"%[1]s","contains":"missing"}
	]`, server.URL)
	var out, stderr bytes.Buffer
	exit := run(t.Context(), []string{"-json", "-"}, strings.NewReader(input), &out, &stderr)
	if exit != 1 || stderr.Len() != 0 || strings.Contains(out.String(), "private") || strings.Contains(out.String(), "healthy") {
		t.Fatalf("exit %d, stdout %q, stderr %q", exit, out.String(), stderr.String())
	}
	var report struct {
		Passed  int
		Results []result
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	got := report.Results
	if len(got) != 4 || report.Passed != 2 || got[0].Name != "api" || !got[0].OK ||
		got[1].Status != 302 || !got[1].OK || got[2].Error != "unexpected status" || got[3].Error != "text missing" {
		t.Fatalf("unexpected report: %s", out.String())
	}
}

func TestDeadlineAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	c := check{URL: server.URL, Expect: 200, Contains: "done"}
	if r := probe(t.Context(), server.Client(), c, 100*time.Millisecond); r.OK || r.Error != "timeout" {
		t.Fatalf("expected timeout, got %+v", r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := probe(ctx, server.Client(), c, time.Second); r.OK || r.Error != "canceled" {
		t.Fatalf("expected cancellation, got %+v", r)
	}
}

func TestReadLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, strings.Repeat("x", bodyLimit)+"outside")
	}))
	defer server.Close()
	c := check{URL: server.URL, Expect: 200, Contains: "outside"}
	if r := probe(t.Context(), server.Client(), c, time.Second); r.OK || r.Error != "text missing" {
		t.Fatalf("expected text missing, got %+v", r)
	}
}

func TestWorkerLimitAndOrder(t *testing.T) {
	// Hold both workers in their handlers, then release the second check first.
	arrivals := make(chan string, 3)
	unblock := map[string]chan struct{}{"/first": make(chan struct{}), "/second": make(chan struct{})}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrivals <- r.URL.Path
		if release := unblock[r.URL.Path]; release != nil {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
	}))
	defer server.Close()
	defer server.CloseClientConnections()
	checks := []check{
		{Name: "first", URL: server.URL + "/first", Expect: 200},
		{Name: "second", URL: server.URL + "/second", Expect: 200},
		{Name: "third", URL: server.URL + "/third", Expect: 200},
	}
	done := make(chan []result, 1)
	go func() { done <- runChecks(t.Context(), checks, 2, 3*time.Second) }()
	for range 2 {
		select {
		case path := <-arrivals:
			if path == "/third" {
				t.Fatal("third request started before a worker was free")
			}
		case <-time.After(time.Second):
			t.Fatal("workers did not run concurrently")
		}
	}
	select {
	case <-arrivals:
		t.Fatal("worker limit exceeded")
	case <-time.After(30 * time.Millisecond):
	}
	close(unblock["/second"])
	select {
	case <-arrivals:
	case <-time.After(time.Second):
		t.Fatal("free worker did not handle queued check")
	}
	close(unblock["/first"])
	for i, r := range <-done {
		if r.Name != checks[i].Name || !r.OK {
			t.Fatalf("result %d: %+v", i, r)
		}
	}
}

func TestInvalidTimeouts(t *testing.T) {
	for _, value := range []string{`null`, `""`, `0`, `500`, `"1"`, `"0s"`, `"-1s"`, `"999999999h"`} {
		raw := fmt.Sprintf(`[{"name":"api","url":"https://example.test","timeout":%s}]`, value)
		var out, stderr bytes.Buffer
		exit := run(t.Context(), []string{"-"}, strings.NewReader(raw), &out, &stderr)
		if exit != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "api: timeout") {
			t.Errorf("timeout %s: exit %d, stdout %q, stderr %q", value, exit, out.String(), stderr.String())
		}
	}
}

type deadlineRecorder struct{ deadline time.Time }

func (r *deadlineRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.deadline, _ = req.Context().Deadline()
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestPerCheckTimeout(t *testing.T) {
	checks, err := readChecks(strings.NewReader(`[
        {"name":"ready","url":"https://example.test","timeout":"750ms"},
        {"name":"default","url":"https://example.test"},
        {"name":"export","url":"https://example.test","timeout":"1m30s"}
    ]`))
	if err != nil {
		t.Fatal(err)
	}
	const fallback = 5 * time.Second
	for i, want := range []time.Duration{750 * time.Millisecond, fallback, 90 * time.Second} {
		// Inspect the outgoing request without sleeping or making a network call.
		recorder := &deadlineRecorder{}
		client := &http.Client{Transport: recorder}
		before := time.Now()
		result := probe(t.Context(), client, checks[i], fallback)
		after := time.Now()
		if !result.OK || recorder.deadline.Before(before.Add(want)) || recorder.deadline.After(after.Add(want)) {
			t.Errorf("%s: deadline %v outside expected range for %v, result %+v", checks[i].Name, recorder.deadline, want, result)
		}
	}
}
