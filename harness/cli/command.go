// Package cli serves the gotato command in the standalone and Desktop builds.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness"
)

// Command runs the shared CLI. Desktop supplies its local preference commands
// without bringing the window or its toolkit into the standalone build.
type Command struct {
	// Preferences runs config list, get, set or reset, which args begins with,
	// on the settings of the window. Nil leaves these commands out.
	Preferences func(home string, args []string) (any, error)
	// PreferenceHelp lists the settings in the manual of those commands.
	PreferenceHelp string
	// OpenDesktop shows a session in the window. Nil leaves session open and
	// --desktop out.
	OpenDesktop func(session string) error
	// NewToolProvider makes the extension of a harness this program runs, the
	// Daemon's or that of --temporary, from the person's configuration
	// directory. The harness closes it. Nil builds the harness without one.
	NewToolProvider func(globalDir string) harness.ToolProvider
}

// invocation is one use of the command, with the streams it was given.
type invocation struct {
	Command

	stdin io.Reader
	// notes takes what is said beside the output.
	out, notes io.Writer
	// jsonErrors writes what goes wrong as JSON, as --json-errors asks.
	jsonErrors bool
}

// toolProvider is the extension of a harness on globalDir, or nil.
func (cmd Command) toolProvider(globalDir string) harness.ToolProvider {
	if cmd.NewToolProvider == nil {
		return nil
	}
	return cmd.NewToolProvider(globalDir)
}

// Execute writes results to stdout and diagnostics to stderr and returns the
// process exit code. Arguments start after the program name.
func (cmd Command) Execute(args []string, in io.Reader, out, stderr io.Writer) int {
	if in == nil {
		in = strings.NewReader("")
	}
	inv := invocation{Command: cmd, stdin: in, out: out, notes: stderr}
	if len(args) > 0 && args[0] == "--json-errors" {
		inv.jsonErrors = true
		args = args[1:]
	}
	err := inv.dispatch(args)
	if err != nil {
		inv.sayError(err, args)
	}
	return exitCode(err)
}

// sayError says what went wrong, and after a wrong use where to read more.
func (inv invocation) sayError(err error, args []string) {
	hint := ""
	if errors.Is(err, ErrUsage) {
		hint = inv.usageHelp(args)
	}
	if inv.jsonErrors {
		_ = json.NewEncoder(inv.notes).Encode(diagnostic(err, hint))
		return
	}
	fmt.Fprintln(inv.notes, "gotato:", err)
	if hint != "" {
		fmt.Fprintln(inv.notes, "See", hint)
	}
}

func (inv invocation) dispatch(args []string) error {
	if len(args) == 0 {
		return inv.dispatchBare()
	}
	ops := inv.operations()
	if topic, form, ok := helpRequest(ops, args); ok {
		return inv.help(topic, form, inv.out)
	}
	if handled, err := inv.handleDaemon(args); handled {
		return err
	}
	switch args[0] {
	case "--version":
		args = append([]string{"version"}, args[1:]...)
	case "run":
		// [CONTRACT] An obsolete invocation must not silently submit its arguments as a paid prompt.
		return usagef("put flags and the prompt directly after gotato. Use -- for literal text")
	}
	if op, rest, ok := find(ops, args); ok {
		return inv.operate(op, rest)
	}
	if op, _, ok := find(inv.desktopOperations(), args); ok {
		return usagef("%s needs the gotato command bundled with Desktop", op.path)
	}
	// [CONTRACT] A mistyped command must not silently become a paid prompt.
	if isGroup(ops, args[0]) {
		return usagef("unknown command")
	}
	if target := commandTypo(ops, args); target != "" {
		return usagef("unknown command %q; did you mean \"gotato %s\"? Use -- for literal text", args[0], target)
	}
	return inv.converse(args)
}

func (inv invocation) handleDaemon(args []string) (bool, error) {
	if args[0] != daemonWord {
		return false, nil
	}
	if len(args) == 1 {
		return true, inv.runDaemon()
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		_, err := fmt.Fprintln(inv.out, "usage: gotato daemon\n\nRun the background harness daemon (started automatically by gotato and Desktop).")
		return true, err
	}
	// [CONTRACT] Extra arguments after daemon must not silently submit as a paid prompt.
	return true, usagef("use gotato daemon (or use -- for literal text)")
}

// commandAliases maps common plural/singular/short mistypings to real command groups.
var commandAliases = map[string]string{
	"sessions":   "session",
	"workspaces": "workspace",
	"tasks":      "task",
	"schedules":  "schedule",
	"configs":    "config",
	"rule":       "rules",
	"proposal":   "proposals",
	"providers":  "config providers",
	"models":     "config models",
	"mcp":        "config mcp",
}

// commandTypo returns the intended command group when args starts with a common
// mistyped command name in command shape (bare word, help flag, or known subcommand).
func commandTypo(ops []operation, args []string) string {
	target, ok := commandAliases[args[0]]
	if !ok {
		return ""
	}
	if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
		return target
	}
	candidate := target + " " + args[1]
	if isGroup(ops, candidate) || slices.ContainsFunc(ops, func(op operation) bool { return op.path == candidate }) {
		return target
	}
	return ""
}

func (inv invocation) dispatchBare() error {
	// [LIVENESS] A bare interactive invocation must not wait for terminal EOF.
	if f, ok := inv.stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return inv.help("", formatText, inv.out)
		}
	}
	input := bufio.NewReader(inv.stdin)
	if _, err := input.Peek(1); err == io.EOF {
		return inv.help("", formatText, inv.out)
	}
	piped := inv
	piped.stdin = input
	return piped.converse(nil)
}

// converse runs the prompts that args give.
func (inv invocation) converse(args []string) error {
	err := interruptible(func(ctx context.Context) error { return inv.run(ctx, args) })
	if errors.Is(err, errHelp) {
		return inv.help("", formatText, inv.out)
	}
	return err
}

// operate runs an operation on the words that follow its path.
func (inv invocation) operate(op operation, given []string) error {
	in, err := op.parse(given)
	if err != nil {
		return err
	}
	in.stdin, in.out, in.daemon = inv.stdin, inv.out, connect
	return interruptible(func(ctx context.Context) error { return op.run(ctx, in) })
}

// interruptible runs do with a context that the first interrupt ends, and
// returns errInterrupted when do failed after it, with what else went wrong.
// The next interrupt ends the program at once.
func interruptible(do func(ctx context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	context.AfterFunc(ctx, stop)
	err := do(ctx)
	switch {
	case err == nil, ctx.Err() == nil, errors.Is(err, errInterrupted):
		return err
	case errors.Is(err, context.Canceled):
		return errInterrupted
	default:
		return errors.Join(errInterrupted, err)
	}
}
