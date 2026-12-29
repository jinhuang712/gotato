package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/signal"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// The exit codes of the command, which are those of a shell where it has one.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitTimeout = 124
	// exitInterrupted is that of a program that Control+C ended.
	exitInterrupted = 130
)

// exitCode is the exit code for the error that ended the command.
func exitCode(err error) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, ErrUsage):
		return exitUsage
	case errors.Is(err, errInterrupted):
		return exitInterrupted
	case errors.Is(err, context.DeadlineExceeded):
		return exitTimeout
	default:
		return exitFailure
	}
}

// run sends the prompts the command line gives, from the current directory,
// to one conversation, and prints the answers or the Events of their Runs. A
// canceled ctx is Control+C.
func (inv invocation) run(ctx context.Context, args []string) error {
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	if o.desktop && inv.OpenDesktop == nil {
		return usagef("--desktop needs the gotato command bundled with Desktop")
	}
	if o.prompts, err = promptsOf(&o, inv.stdin); err != nil {
		return err
	}
	if o.dryRun {
		return o.preview(inv.out)
	}
	if o.temporary {
		if extra := temporaryStopSignals(); len(extra) > 0 {
			var stop context.CancelFunc
			ctx, stop = signal.NotifyContext(ctx, extra...)
			defer stop()
		}
	}
	if o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.timeout)
		defer cancel()
	}
	return inv.follow(ctx, &o)
}

func (o *options) preview(out io.Writer) error {
	workspace := o.workspace
	if o.session != "" && (!o.fork || !o.dirSet) {
		workspace = ""
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"dry_run": true, "directory": workspace, "unbound": o.unbound, "model": o.model, "effort": o.effort,
		"prompt_count": len(o.prompts), "attachments": o.attachments, "format": o.format,
		"session_id": o.session, "continue": o.cont, "temporary": o.temporary, "fork": o.fork,
		"no_subagents": o.noSubagents, "at": o.at, "before": o.before, "title": o.title,
		"desktop": o.desktop, "timeout": o.timeout.String(), "output": o.output,
	})
}

// follow creates or selects the Session once. An optional window follows
// that ID without submitting the prompt again.
func (inv invocation) follow(ctx context.Context, o *options) (err error) {
	c, closeHarness, err := inv.open(ctx, o)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	catalog := inv.sayProblems(ctx, c, o.workspace)
	if catalog != nil && !catalog.KeySet {
		return noKeyError()
	}
	session, after, err := sessionFor(ctx, c, o)
	if err != nil {
		return err
	}
	render, finish := o.outputFor(inv.out, session, inv.warn)
	if o.title != "" && !o.fork {
		if err := c.Rename(ctx, session, o.title); err != nil {
			return finish(err)
		}
	}
	if o.desktop {
		if err := inv.OpenDesktop(session); err != nil {
			return finish(err)
		}
	}
	err = follow(ctx, c, session, conversation{
		prompts: o.prompts, attachments: o.attachments, model: o.model, effort: o.effort,
		render: render, after: after, mark: inv.progressFor(o),
	})
	return finish(wrapTimeout(ctx, o.timeout, err))
}

func wrapTimeout(ctx context.Context, limit time.Duration, err error) error {
	if errors.Is(err, errInterrupted) && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("timed out after %s (%w)", limit, context.DeadlineExceeded)
	}
	if limit > 0 && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timed out after %s (%w)", limit, context.DeadlineExceeded)
	}
	return err
}

func noKeyError() error {
	return &client.Error{
		Status:  http.StatusBadRequest,
		Code:    contract.CodeNoKey,
		Message: "no provider is connected yet; set a key with 'gotato config providers key <provider>' or sign in with 'gotato config providers sign-in chatgpt'",
	}
}

// open reaches the harness the options ask for: the Daemon, or a harness of
// this process that keeps nothing. The function it returns closes what open
// started.
func (inv invocation) open(ctx context.Context, o *options) (*client.Client, func() error, error) {
	if o.temporary {
		home, err := homeDir()
		if err != nil {
			return nil, nil, err
		}
		global := local.DirsOf(home).Global
		c, closeHarness, err := serve(local.Config{GlobalDir: global, ToolProvider: inv.toolProvider(global)})
		if err != nil {
			return nil, nil, err
		}
		return c, func() error {
			inv.sayDropped(ctx, c)
			return closeHarness()
		}, nil
	}
	c, err := connect(ctx)
	return c, func() error { return nil }, err
}

// sayProblems writes to notes what could not be read of the person's files,
// such as a key of the models file that names nothing or a broken mcp.json,
// one line each. It returns the catalog when fetched so follow can check KeySet.
func (inv invocation) sayProblems(ctx context.Context, c *client.Client, workspace string) *contract.Catalog {
	var out *contract.Catalog
	if catalog, err := c.Catalog(ctx, workspace); err == nil {
		out = &catalog
		for _, problem := range catalog.Problems {
			inv.warn(problem.String())
		}
	}
	if servers, err := c.MCPServers(ctx); err == nil {
		for _, problem := range servers.Problems {
			inv.warn(problem.String())
		}
	}
	return out
}

// warn writes to notes what does not fail the command, as one line.
func (inv invocation) warn(message string) {
	if inv.jsonErrors {
		_ = json.NewEncoder(inv.notes).Encode(map[string]string{"kind": "warning", "message": message})
		return
	}
	fmt.Fprintln(inv.notes, "gotato:", message)
}
