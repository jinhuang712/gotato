package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
)

// signInVariable names a provider to sign in to, in place of sending a
// prompt.
const signInVariable = "GOTATO_SIGN_IN"

// signInPoll is how often a sign-in's state is read while it is pending.
const signInPoll = 250 * time.Millisecond

// The exit codes of the command, besides 0 for success and 1 for any other
// failure.
const (
	exitUsage       = 2
	exitInterrupted = 130
	exitTimeout     = 124
)

// exitCode is the exit code for the error run returned: 0 for none, 2 for a
// wrong use, 130 for Control+C and 1 for anything else.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrUsage):
		return exitUsage
	case errors.Is(err, context.DeadlineExceeded):
		return exitTimeout
	case errors.Is(err, errInterrupted):
		return exitInterrupted
	default:
		return 1
	}
}

// run sends the prompts the command line gives, from the current directory,
// to one conversation, and writes the answers or the Events of their Runs to
// out. A canceled ctx is Control+C. What the command says beside the output
// goes to notes: a sign-in's address, and the problems of the person's files.
func (cmd Command) run(ctx context.Context, args []string, stdin io.Reader, out, notes io.Writer) error {
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	if o.desktop && cmd.OpenDesktop == nil {
		return fmt.Errorf("%w: --desktop needs the gotato command bundled with Desktop", ErrUsage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	if id := os.Getenv(signInVariable); id != "" && !o.dryRun {
		return signIn(ctx, local.Config{GlobalDir: local.DirsOf(home).Global}, id, notes, out)
	}
	if o.prompts, err = promptsOf(o, stdin); err != nil {
		return err
	}
	if o.dryRun {
		return o.preview(out)
	}
	if o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.timeout)
		defer cancel()
	}
	return cmd.converse(ctx, home, o, out, notes)
}

func (o options) preview(out io.Writer) error {
	workspace := o.dir
	if o.session != "" {
		workspace = ""
	}
	if o.json {
		o.format = "jsonl"
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"dry_run": true, "directory": workspace, "model": o.model, "effort": o.effort,
		"prompt_count": len(o.prompts), "attachments": o.attachments, "format": o.format,
		"session_id": o.session, "continue": o.cont, "temporary": o.temporary, "fork": o.fork,
		"desktop": o.desktop, "timeout": o.timeout.String(), "output": o.output,
	})
}

// converse creates or selects the Session once. An optional window follows
// that ID without submitting the prompt again.
func (cmd Command) converse(ctx context.Context, home string, o options, out, notes io.Writer) (err error) {
	c, closeHarness, err := open(ctx, home, o)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	cmd.sayProblems(ctx, c, o.dir, notes)
	session, after, err := sessionFor(ctx, c, o.dir, o)
	if err != nil {
		return err
	}
	render, finish := o.outputFor(out, session)
	if o.title != "" {
		if err := c.Rename(ctx, session, o.title); err != nil {
			return finish(err)
		}
	}
	if o.desktop {
		if err := cmd.OpenDesktop(session); err != nil {
			return finish(err)
		}
	}
	conv := o.conversation(render, after)
	err = follow(ctx, c, session, conv)
	if errors.Is(err, errInterrupted) && ctx.Err() == context.DeadlineExceeded {
		err = context.DeadlineExceeded
	}
	return finish(err)
}

func (o options) conversation(render renderer, after uint64) conversation {
	conv := conversation{prompts: o.prompts, model: o.model, effort: o.effort, render: render, after: after, attachments: o.attachments}
	if len(conv.attachments) > 0 {
		var labels []string
		for _, file := range conv.attachments {
			labels = append(labels, file.Mark())
		}
		conv.prompts[0] += "\n" + strings.Join(labels, " ")
	}
	return conv
}

// open reaches the harness the options ask for: the Daemon, or a harness of
// this process that keeps nothing. The function it returns closes what open
// started.
func open(ctx context.Context, home string, o options) (*client.Client, func() error, error) {
	if o.temporary {
		return serve(local.Config{GlobalDir: local.DirsOf(home).Global})
	}
	c, err := connect(ctx, home)
	return c, func() error { return nil }, err
}

// sayProblems writes to notes what could not be read of the person's files,
// such as a key of the models file that names nothing, one line each. The
// window shows the same in its Settings, and the command has no other place
// to say it.
func (cmd Command) sayProblems(ctx context.Context, c *client.Client, workspace string, notes io.Writer) {
	catalog, err := c.Catalog(ctx, workspace)
	if err != nil {
		return
	}
	for _, problem := range catalog.Problems {
		if cmd.jsonErrors {
			_ = json.NewEncoder(notes).Encode(map[string]string{"kind": "warning", "message": problem})
		} else {
			fmt.Fprintln(notes, "gotato run:", problem)
		}
	}
}
