package main

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
)

// headerTimeout bounds how long the harness waits for a request's headers.
const headerTimeout = 10 * time.Second

// serve starts a harness that keeps its Sessions in memory, on a socket
// only this process's user can reach, and returns a Client of it. It reads
// the person's key file and models file as the Daemon does.
func serve(cfg local.Config) (*client.Client, func() error, error) {
	cfg.Instance = cmp.Or(cfg.Instance, "gotato-run")
	harness, err := local.New(cfg)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "gotato-run-")
	if err != nil {
		return nil, nil, errors.Join(err, harness.Close(context.Background()))
	}
	socket := filepath.Join(dir, "run.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, nil, errors.Join(err, harness.Close(context.Background()), os.RemoveAll(dir))
	}
	server := &http.Server{Handler: harness.Handler(), ReadHeaderTimeout: headerTimeout}
	go func() { _ = server.Serve(listener) }()
	closeAll := func() error {
		return errors.Join(server.Close(), harness.Close(context.Background()), os.RemoveAll(dir))
	}
	return client.New(client.Config{Socket: socket}), closeAll, nil
}
