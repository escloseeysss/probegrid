package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"text/tabwriter"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("probegrid", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workers := flags.Int("workers", 4, "concurrent requests (1-64)")
	timeout := flags.Duration("timeout", 3*time.Second, "default request timeout when a check omits timeout")
	jsonOut := flags.Bool("json", false, "write a JSON report")
	demo := flags.Bool("demo", false, "use a temporary local server")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: probegrid [options] <checks.json | - | -demo>")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if (*demo && flags.NArg() != 0) || (!*demo && flags.NArg() != 1) {
		flags.Usage()
		return 2
	}
	if *workers < 1 || *workers > 64 || *timeout <= 0 {
		fmt.Fprintln(stderr, "workers must be 1-64 and timeout must be positive")
		return 2
	}

	input := stdin
	if *demo {
		reader, stop, err := startDemo()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		defer stop()
		input = reader
	} else if path := flags.Arg(0); path != "-" {
		file, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		defer file.Close()
		input = file
	}
	checks, err := readChecks(input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	results := runChecks(ctx, checks, *workers, *timeout)
	passed := 0
	for _, r := range results {
		if r.OK {
			passed++
		}
	}
	if *jsonOut {
		err = json.NewEncoder(stdout).Encode(struct {
			Passed  int      `json:"passed"`
			Results []result `json:"results"`
		}{passed, results})
	} else {
		err = table(stdout, results, passed)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if passed != len(results) {
		return 1
	}
	return 0
}

func table(w io.Writer, results []result, passed int) error {
	t := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(t, "CHECK\tHTTP\tWANT\tTIME\tRESULT")
	for _, r := range results {
		status := "-"
		if r.Status != 0 {
			status = fmt.Sprint(r.Status)
		}
		label := "PASS"
		if !r.OK {
			label = "FAIL  " + r.Error
		}
		fmt.Fprintf(t, "%s\t%s\t%d\t%dms\t%s\n", r.Name, status, r.Expected, r.DurationMS, label)
	}
	if err := t.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\n%d/%d checks passed\n", passed, len(results))
	return err
}
