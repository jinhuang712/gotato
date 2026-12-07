// Command refservice is the reference service that GOALS.md B10 (startup
// time) and C1 (footprint) measure: the smallest program a team would write
// to embed Gotato in a Go service. It imports the core, the Runner, a file
// store, the HTTP handler and a model from package wire, and nothing else.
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
	// readHeaderTimeout caps how long the server waits for a request's headers.
	readHeaderTimeout = 10 * time.Second
	// shutdownTimeout caps how long the server sends its last answers once the Runner has drained.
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
	// The order host.Config gives: the Runs in flight finish, their answers are
	// sent, and then the Instance's Liveness row goes.
	drainErr := runner.Drain(context.Background())
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return errors.Join(drainErr, srv.Shutdown(shutdown), runner.Close(shutdown))
}
