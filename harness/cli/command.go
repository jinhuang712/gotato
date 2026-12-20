// Package cli serves the gotato command in the standalone and Desktop builds.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// Command runs the shared CLI. Desktop supplies its local preference commands
// without bringing the window or its toolkit into the standalone build.
type Command struct {
	Preferences    func(home string, args []string) (any, error)
	PreferenceHelp string
	OpenDesktop    func(session string) error
	jsonErrors     bool
}

// Execute writes results to stdout and diagnostics to stderr and returns the
// process exit code. Arguments start after the program name.
func (cmd Command) Execute(args []string, in io.Reader, out, stderr io.Writer) int {
	cmd.jsonErrors = len(args) > 0 && args[0] == "--json-errors"
	if cmd.jsonErrors {
		args = args[1:]
	}
	err := cmd.dispatch(args, in, out, stderr)
	if err == nil {
		return 0
	}
	hint := ""
	if errors.Is(err, ErrUsage) {
		hint = "gotato --help"
		if len(args) > 0 && args[0] == "run" {
			hint = "gotato run --help"
		}
	}
	if cmd.jsonErrors {
		_ = json.NewEncoder(stderr).Encode(diagnostic(err, hint))
	} else {
		fmt.Fprintln(stderr, "gotato:", err)
		if hint != "" {
			fmt.Fprintln(stderr, "See", hint)
		}
	}
	return exitCode(err)
}

func (cmd Command) dispatch(args []string, in io.Reader, out, stderr io.Writer) error {
	if topic, format, ok := cmd.helpRequest(args); ok {
		return cmd.help(topic, format, out)
	}
	if isDaemon(args) {
		return runDaemon()
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "version") {
		return json.NewEncoder(out).Encode(version())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if args[0] == "run" {
		// After the first interrupt the next one exits immediately.
		go func() { <-ctx.Done(); stop() }()
		err := cmd.run(ctx, args[1:], in, out, stderr)
		if errors.Is(err, errHelp) {
			return cmd.help("run", "text", out)
		}
		return err
	}
	if !cmd.known(args) {
		return fmt.Errorf("%w: unknown command, see gotato --help", ErrUsage)
	}
	return cmd.manage(ctx, args, in, out)
}

func (cmd Command) manage(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if args[0] == "config" && cmd.Preferences != nil && isPreference(args[1]) {
		value, err := cmd.Preferences(home, args[1:])
		return writeResult(out, value, err)
	}
	c, err := connect(ctx, home)
	if err != nil {
		return err
	}
	if args[0] == "config" {
		return serviceConfig(ctx, c, args[1:], in, out)
	}
	if args[0] == "session" && args[1] == "open" {
		return cmd.reveal(ctx, c, args[2:], out)
	}
	value, err := management(ctx, c, args, in)
	return writeResult(out, value, err)
}

func (cmd Command) reveal(ctx context.Context, c *client.Client, ids []string, out io.Writer) error {
	if len(ids) != 1 {
		return fmt.Errorf("%w: use gotato session open ID", ErrUsage)
	}
	if _, err := lastEventOf(ctx, c, ids[0]); err != nil {
		return err
	}
	return writeResult(out, map[string]string{"session_id": ids[0]}, cmd.OpenDesktop(ids[0]))
}

func writeResult(out io.Writer, v any, err error) error {
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(v)
}

func management(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	switch args[0] {
	case "session":
		return sessionCommand(ctx, c, args[1:], in)
	case "workspace":
		return workspaceCommand(ctx, c, args[1:])
	case "status":
		if len(args) == 1 {
			return c.Status(ctx)
		}
	case "task":
		if len(args) == 2 && args[1] == "list" {
			return c.Tasks(ctx)
		}
		if len(args) == 3 && args[1] == "stop" {
			return serviceChanged(c.StopTask(ctx, args[2]))
		}
	}
	return nil, ErrUsage
}

func workspaceCommand(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch args[0] {
	case "list":
		if len(args) == 1 {
			return c.Workspaces(ctx)
		}
	case "create":
		if len(args) >= 2 {
			folders, err := foldersOf(args[2:])
			if err != nil {
				return nil, err
			}
			return c.NewWorkspace(ctx, contract.NewWorkspace{Name: args[1], Folders: folders})
		}
	case "rename":
		if len(args[1:]) == 2 {
			return c.ChangeWorkspace(ctx, args[1], contract.ChangeWorkspace{Name: &args[2]})
		}
	}
	return nil, ErrUsage
}

func foldersOf(names []string) ([]string, error) {
	folders := make([]string, 0, len(names))
	for _, name := range names {
		dir, err := directory(name)
		if err != nil {
			return nil, err
		}
		folders = append(folders, dir)
	}
	return folders, nil
}

func version() map[string]string {
	v := map[string]string{"name": "gotato", "version": "devel"}
	if info, ok := debug.ReadBuildInfo(); ok {
		v["version"] = strings.Trim(info.Main.Version, "()")
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				v["revision"] = setting.Value
			}
		}
	}
	return v
}
