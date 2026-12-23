package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
)

// A server told to stop answers the requests it has begun.
func TestServeWaitsForAnOpenRequest(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	answer := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			stop()
			<-answer
			_, _ = io.WriteString(w, "whole")
		}))
	}()
	go func() {
		<-ctx.Done()
		close(answer)
	}()
	response, err := http.Get("http://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "whole" {
		t.Fatalf("body = %q, err = %v", body, err)
	}
	if err := <-served; err != nil {
		t.Fatalf("serve = %v", err)
	}
}
