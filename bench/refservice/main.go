// Command refservice is the reference service whose startup time and footprint
// are measured: the smallest program a team would write to embed Gotato in a Go
// service. It serves one Agent over HTTP, with a model of package wire and a
// file store.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

const (
	// readHeaderTimeout caps the wait for a request's headers.
	readHeaderTimeout = 10 * time.Second
	// shutdownTimeout caps each step after the drain: the sending of the last
	// answers, and the removal of the Instance's Liveness row.
	shutdownTimeout = 5 * time.Second
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	storeDir := flag.String("store", "", "session store directory (default: a temp dir)")
	endpoint := flag.String("endpoint", "http://127.0.0.1:9/v1/chat/completions", "model endpoint (never called by the benchmark)")
	modelName := flag.String("model", "reference", "model name")
	flag.Parse()

	if err := run(*addr, *storeDir, *endpoint, *modelName); err != nil {
		log.Fatal(err)
	}
}

func run(addr, storeDir, endpoint, modelName string) error {
	if storeDir == "" {
		dir, err := os.MkdirTemp("", "refservice-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		storeDir = dir
	}
	st, err := store.NewFileStore(storeDir)
	if err != nil {
		return err
	}
	m, err := wire.New(wire.ChatCompletions{}, wire.Connection{Endpoint: endpoint},
		models.ModelConfig{Name: modelName, Facts: models.ModelFacts{Window: models.WindowUnknown()}})
	if err != nil {
		return err
	}
	profiles := profile.NewRegistry(nil)
	if err := profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "assistant", Model: m, ModelName: modelName}); err != nil {
		return err
	}
	runner, err := host.New(host.Config{
		Store:    store.Store{Records: st, Liveness: st},
		Profiles: profiles, DefaultAgent: "assistant",
	})
	if err != nil {
		return err
	}
	return errors.Join(serve(addr, runner), within(shutdownTimeout, runner.Close))
}

// serve answers requests on addr until a signal asks the process to stop, and
// then lets the Runs in flight finish and their answers go out.
func serve(addr string, runner *host.Runner) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("listening %s\n", ln.Addr())

	srv := &http.Server{Handler: httpapi.New(runner), ReadHeaderTimeout: readHeaderTimeout}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	// From here a second signal ends the process at once, so a person can stop
	// a drain that takes too long.
	stop()
	return errors.Join(runner.Drain(context.Background()), within(shutdownTimeout, srv.Shutdown))
}

// within runs a step of the shutdown for at most limit.
func within(limit time.Duration, step func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return step(ctx)
}
