package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

type check struct {
	Name     string
	URL      string
	Expect   int
	Contains string
	Timeout  time.Duration
}

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,39}$`)

func readChecks(r io.Reader) ([]check, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var raw []struct {
		Name     string          `json:"name"`
		URL      string          `json:"url"`
		Expect   *int            `json:"expect"`
		Contains string          `json:"contains"`
		Timeout  json.RawMessage `json:"timeout"`
	}
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid checks: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("expected a single JSON array")
	}
	if len(raw) == 0 {
		return nil, errors.New("provide at least one check")
	}

	seen := make(map[string]bool)
	checks := make([]check, 0, len(raw))
	for i, c := range raw {
		if !validName.MatchString(c.Name) {
			return nil, fmt.Errorf("check %d: invalid name", i+1)
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("duplicate check name %q", c.Name)
		}
		seen[c.Name] = true
		u, err := url.Parse(c.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("%s: expected an HTTP(S) URL without credentials or fragments", c.Name)
		}
		status := http.StatusOK
		if c.Expect != nil {
			status = *c.Expect
		}
		if status < 200 || status > 599 {
			return nil, fmt.Errorf("%s: expected status must be between 200 and 599", c.Name)
		}
		if len(c.Contains) > bodyLimit {
			return nil, fmt.Errorf("%s: match text exceeds the body limit", c.Name)
		}
		var timeout time.Duration
		if c.Timeout != nil {
			var value string
			if err := json.Unmarshal(c.Timeout, &value); err != nil {
				return nil, fmt.Errorf("%s: timeout must be a duration string", c.Name)
			}
			timeout, err = time.ParseDuration(value)
			if err != nil || timeout <= 0 {
				return nil, fmt.Errorf("%s: timeout must be a positive duration such as 750ms or 2s", c.Name)
			}
		}
		checks = append(checks, check{
			Name: c.Name, URL: c.URL, Expect: status, Contains: c.Contains, Timeout: timeout,
		})
	}
	return checks, nil
}
