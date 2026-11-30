// Command gotato-run runs one prompt through the harness with no window. It
// starts the harness in its own process, talks to it as any Client does,
// prints each Event of the Run as a line of JSON and exits when the Run
// settles. It is a tool for tests and measurements: its flags, fields and
// exit codes promise nothing.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/gotato"

	"github.com/jinhuang712/gotato/apps/desktop/client"
	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/local"
	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
)

// headerTimeout bounds how long the harness waits for a request's headers.
const headerTimeout = 10 * time.Second

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gotato-run:", err)
		os.Exit(1)
	}
}

// run sends the words of args as one prompt, in the current directory, and
// writes the Run's Events to out.
func run(args []string, out io.Writer) (err error) {
	prompt := strings.TrimSpace(strings.Join(args, " "))
	if prompt == "" {
		return errors.New("no prompt given")
	}
	cfg, err := provider.FromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	daemon, closeHarness, err := serve(cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("find the current directory: %w", err)
	}
	session, err := daemon.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		return err
	}
	return follow(ctx, daemon, session.ID, prompt, out)
}

// serve starts a harness that keeps its Sessions in memory, on a socket
// only this process's user can reach, and returns a Client of it.
func serve(cfg provider.Config) (*client.Client, func() error, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, fmt.Errorf("find the home directory: %w", err)
	}
	harness, err := local.New(local.Config{
		GlobalDir: local.DirsOf(home).Global,
		Provider:  func() provider.Config { return cfg },
	})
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

// follow watches the Session, sends the prompt once the watch is attached,
// and prints each Event until the Run ends.
func follow(ctx context.Context, daemon *client.Client, session, prompt string, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	p := &printer{out: out, attached: make(chan struct{}, 1), ended: make(chan gotato.RunEnded, 1)}
	watched, stopped := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(stopped)
		watched <- daemon.Watch(ctx, session, client.Watcher{Apply: p.apply, Reset: func() {}, State: p.state})
	}()
	// [CONCURRENCY] the watch ends before follow returns, so nothing is written to out after it.
	defer func() {
		cancel()
		<-stopped
	}()
	select {
	case <-p.attached:
	case err := <-watched:
		return err
	}
	if err := daemon.Prompt(ctx, session, contract.Prompt{Text: prompt}); err != nil {
		return err
	}
	select {
	case end := <-p.ended:
		if err := p.failure(); err != nil {
			return err
		}
		if end.Status != gotato.RunStatusCompleted {
			return fmt.Errorf("the Run ended as %s: %s", end.Status, end.Cause)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// printer writes the Events of one Run as lines of JSON, from the watch's
// goroutine, and stops at the Run's end.
type printer struct {
	out      io.Writer
	attached chan struct{}
	ended    chan gotato.RunEnded

	mu     sync.Mutex
	done   bool
	failed error
}

// apply prints one Event, and nothing after the Run's end.
func (p *printer) apply(e gotato.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return
	}
	p.failed = errors.Join(p.failed, printEvent(p.out, e))
	if end, ok := e.(gotato.RunEnded); ok {
		p.done = true
		p.ended <- end
	}
}

// state reports the first time the watch is attached.
func (p *printer) state(state client.ConnState, _ error) {
	if state != client.ConnStateConnected {
		return
	}
	select {
	case p.attached <- struct{}{}:
	default:
	}
}

// failure is what printing could not write.
func (p *printer) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed
}

// printEvent writes one Event as a line of JSON.
func printEvent(out io.Writer, event gotato.Event) error {
	line, err := gotato.MarshalEvent(event)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", line)
	return err
}
