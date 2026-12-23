// Command fakemodel serves models/wiretest on a port, for a test that runs
// outside the Go process, such as the local cluster. See the package
// documentation for the endpoints and the quirks.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/models/wiretest"
)

const (
	// readHeaderTimeout bounds the time a client may take to send its headers.
	readHeaderTimeout = 10 * time.Second
	// shutdownTimeout bounds the wait for open requests when the server stops.
	shutdownTimeout = 5 * time.Second
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	flag.Parse()
	if err := run(*addr); err != nil {
		fmt.Fprintln(os.Stderr, "fakemodel:", err)
		os.Exit(1)
	}
}

// run serves addr until the process is told to stop: by a person with an interrupt,
// or by a cluster with SIGTERM.
func run(addr string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "fakemodel: listening on", listener.Addr())
	return serve(ctx, listener, wiretest.New())
}

// serve answers requests until ctx ends, and then waits for the open ones.
func serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: readHeaderTimeout}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdown)
}
