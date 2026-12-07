// Command gotato-run runs prompts through the harness with no window. With
// words, or with standard input, it sends the prompt to a conversation and
// prints the final answer of the Run as text, or each Event as a line of JSON
// with --json. The conversation lives in a Daemon, which the command finds or
// starts, so it stays when the command ends and --continue or --session goes
// on with it; --temporary runs the harness in the command's own process with
// its Sessions in memory instead. --prompts sends the prompts of a file, in
// order, to one conversation. Control+C stops the Run in flight and exits
// 130. With the one argument daemon it runs the Daemon, which a Client
// starts. With GOTATO_SIGN_IN=chatgpt it sends no prompt: it starts a sign-in
// with ChatGPT, writes the URL to open to stderr, waits until the sign-in
// connects or fails, prints its outcome as one line of JSON and exits. Its
// flags, its output and its exit codes are a contract that a script may rely
// on: 0 when every Run completed, 1 when one did not or anything else failed,
// 2 for a wrong use, and 130 after Control+C.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
)

func main() {
	os.Exit(execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// execute runs the command with args, and returns its exit code. What it says
// besides the output goes to stderr.
func execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if isDaemon(args) {
		return finish(runDaemon(), stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// After the first Control+C is taken, the next one ends the process at once.
	go func() {
		<-ctx.Done()
		stop()
	}()
	err := run(ctx, args, stdin, stdout, stderr)
	if errors.Is(err, errHelp) {
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	}
	return finish(err, stderr)
}

// finish says err on stderr, with the usage for a wrong use, and returns the
// exit code it makes.
func finish(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	_, _ = fmt.Fprintln(stderr, "gotato-run:", err)
	if errors.Is(err, errUsage) {
		_, _ = fmt.Fprint(stderr, usage)
	}
	return exitCode(err)
}

// exitCode is the exit code for the error run returned: 0 for none, 2 for a
// wrong use, 130 for Control+C and 1 for anything else.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return exitUsage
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
func run(ctx context.Context, args []string, stdin io.Reader, out, notes io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home directory: %w", err)
	}
	if id := os.Getenv(signInVariable); id != "" {
		return signIn(ctx, local.Config{GlobalDir: local.DirsOf(home).Global}, id, notes, out)
	}
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	if o.prompts, err = promptsOf(o, stdin); err != nil {
		return err
	}
	return converse(ctx, home, o, out, notes)
}

// converse sends the prompts of the options to the conversation they choose,
// on the harness they choose, and closes the harness it started.
func converse(ctx context.Context, home string, o options, out, notes io.Writer) (err error) {
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("find the current directory: %w", err)
	}
	c, closeHarness, err := open(ctx, home, o)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeHarness()) }()
	sayProblems(ctx, c, workspace, notes)
	session, after, err := sessionFor(ctx, c, workspace, o)
	if err != nil {
		return err
	}
	conv := conversation{prompts: o.prompts, model: o.model, effort: o.effort, render: o.renderer(out), after: after}
	return follow(ctx, c, session, conv)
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
func sayProblems(ctx context.Context, c *client.Client, workspace string, notes io.Writer) {
	catalog, err := c.Catalog(ctx, workspace)
	if err != nil {
		return
	}
	for _, problem := range catalog.Problems {
		_, _ = fmt.Fprintln(notes, "gotato-run:", problem)
	}
}
