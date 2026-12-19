package main

import (
	_ "embed"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

//go:embed examples/checks.json
var example string

func startDemo() (io.Reader, func(), error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "status=ready")
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.Handle("/login", http.RedirectHandler("/signin", http.StatusFound))
	server := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	go server.Serve(listener)
	config := strings.ReplaceAll(example, "127.0.0.1:8080", listener.Addr().String())
	return strings.NewReader(config), func() { server.Close() }, nil
}
