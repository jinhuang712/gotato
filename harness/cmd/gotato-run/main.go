// Command gotato-run runs prompts through the harness with no window. It
// starts the harness in its own process, talks to it as any Client does,
// and sends the prompts in order to one Session, each once the Run before
// it completed. It prints each Event of the Runs as a line of JSON and exits
// when the last Run settles, or one ends without completing. One prompt is
// the words of its arguments; several are a JSON array of strings in the
// file GOTATO_PROMPTS names. With GOTATO_SIGN_IN=chatgpt it sends no prompt:
// it starts a sign-in with ChatGPT, writes the URL to open to stderr, waits
// until the sign-in connects or fails, prints its outcome as one line of
// JSON and exits. It is a tool for tests and measurements: its flags, fields
// and exit codes promise nothing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// The variables that choose the model of the Run: a "<provider>/<model>"
// and an effort. Empty is the person's default.
const (
	modelVariable  = "GOTATO_MODEL"
	effortVariable = "GOTATO_EFFORT"
)

// promptsVariable names a file that holds the prompts to send in order, as
// a JSON array of strings, in place of the prompt the arguments give.
const promptsVariable = "GOTATO_PROMPTS"

// signInVariable names a provider to sign in to, in place of sending a
// prompt.
const signInVariable = "GOTATO_SIGN_IN"

// signInPoll is how often a sign-in's state is read while it is pending.
const signInPoll = 250 * time.Millisecond

// headerTimeout bounds how long the harness waits for a request's headers.
const headerTimeout = 10 * time.Second

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "gotato-run:", err)
		os.Exit(1)
	}
}

// run sends the prompts, in the current directory, on the model
// GOTATO_MODEL names, to one Session, and writes the Events of their Runs to
// out. The prompts are the words of args as one prompt, or the JSON array of
// strings in the file GOTATO_PROMPTS names. What the command says beside the
// Events goes to notes: a sign-in's address, and the problems of the person's
// files.
func run(args []string, out, notes io.Writer) (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	cfg := local.Config{GlobalDir: local.DirsOf(home).Global}
	if id := os.Getenv(signInVariable); id != "" {
		return signIn(ctx, cfg, id, notes, out)
	}
	prompts, err := promptsOf(args, os.Getenv(promptsVariable))
	if err != nil {
		return err
	}
	daemon, closeHarness, err := serve(cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("find the current directory: %w", err)
	}
	sayProblems(ctx, daemon, workspace, notes)
	session, err := daemon.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		return err
	}
	c := conversation{prompts: prompts, model: os.Getenv(modelVariable), effort: os.Getenv(effortVariable)}
	return follow(ctx, daemon, session.ID, c, out)
}

// sayProblems writes to notes what could not be read of the person's files,
// such as a key of the models file that names nothing, one line each. The
// window shows the same in its Settings, and the command has no other place
// to say it.
func sayProblems(ctx context.Context, daemon *client.Client, workspace string, notes io.Writer) {
	catalog, err := daemon.Catalog(ctx, workspace)
	if err != nil {
		return
	}
	for _, problem := range catalog.Problems {
		_, _ = fmt.Fprintln(notes, "gotato-run:", problem)
	}
}

// promptsOf is the prompts of a run: those of the file named by path, a JSON
// array of strings, or else the words of args as one prompt.
func promptsOf(args []string, path string) ([]string, error) {
	prompt := strings.TrimSpace(strings.Join(args, " "))
	if path == "" {
		if prompt == "" {
			return nil, errors.New("no prompt given")
		}
		return []string{prompt}, nil
	}
	if prompt != "" {
		return nil, fmt.Errorf("give the prompts either as arguments or in %s, not both", promptsVariable)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the prompts: %w", err)
	}
	var prompts []string
	if err := json.Unmarshal(raw, &prompts); err != nil {
		return nil, fmt.Errorf("read the prompts of %s: %w", path, err)
	}
	if len(prompts) == 0 || slices.ContainsFunc(prompts, func(p string) bool { return strings.TrimSpace(p) == "" }) {
		return nil, fmt.Errorf("%s holds no prompts, or an empty one", path)
	}
	return prompts, nil
}

// conversation is what a run sends: its prompts in order, each on the same
// model and effort.
type conversation struct {
	prompts       []string
	model, effort string
}

// serve starts a harness that keeps its Sessions in memory, on a socket
// only this process's user can reach, and returns a Client of it. It reads
// the person's key file and models file as the Daemon does.
func serve(cfg local.Config) (*client.Client, func() error, error) {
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

// follow watches the Session, sends the first prompt once the watch is
// attached and each next one once the Run before it completed, and prints
// each Event until the last Run ends or one does not complete.
func follow(ctx context.Context, daemon *client.Client, session string, c conversation, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	p := &printer{out: out, runs: len(c.prompts), attached: make(chan struct{}, 1), ended: make(chan core.RunEnded, len(c.prompts))}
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
	for _, text := range c.prompts {
		if err := prompt(ctx, daemon, session, contract.Prompt{Text: text, Model: c.model, Effort: c.effort}, p); err != nil {
			return err
		}
	}
	return nil
}

// prompt sends one prompt and waits for its Run to end, and fails unless it
// completed.
func prompt(ctx context.Context, daemon *client.Client, session string, prompt contract.Prompt, p *printer) error {
	if err := daemon.Prompt(ctx, session, prompt); err != nil {
		return err
	}
	select {
	case end := <-p.ended:
		if err := p.failure(); err != nil {
			return err
		}
		if end.Status != core.RunStatusCompleted {
			if end.Error == "" {
				return fmt.Errorf("the Run ended as %s: %s", end.Status, end.Cause)
			}
			return fmt.Errorf("the Run ended as %s: %s: %s", end.Status, end.Cause, end.Error)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// printer writes the Events of the Runs as lines of JSON, from the watch's
// goroutine, and stops at the end of the last Run or of one that did not
// complete.
type printer struct {
	out io.Writer
	// runs is the count of Runs still to end.
	runs     int
	attached chan struct{}
	ended    chan core.RunEnded

	mu     sync.Mutex
	done   bool
	failed error
}

// apply prints one Event, and nothing after the last Run's end.
func (p *printer) apply(e core.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done {
		return
	}
	p.failed = errors.Join(p.failed, printEvent(p.out, e))
	if end, ok := e.(core.RunEnded); ok {
		p.runs--
		p.done = p.runs == 0 || end.Status != core.RunStatusCompleted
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
func printEvent(out io.Writer, event core.Event) error {
	line, err := core.MarshalEvent(event)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", line)
	return err
}
