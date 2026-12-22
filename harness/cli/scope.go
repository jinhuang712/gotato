package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

type scopeFlags struct {
	dir    string
	dirSet bool
	detach bool
}

func (f *scopeFlags) flagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("workspace", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.dir, "cd", "", "assign or switch the session to DIR")
	fs.Var(fs.Lookup("cd").Value, "C", "cd")
	fs.BoolVar(&f.detach, "detach", false, "detach the session from its workspace (make it unbound)")
	return fs
}

func sessionWorkspace(ctx context.Context, c *client.Client, id string, rest []string) (any, error) {
	var f scopeFlags
	fs := f.flagSet()
	if err := parseSessionFlags(fs, rest); err != nil {
		return nil, err
	}
	f.dirSet = flagVisited(fs, "cd") || flagVisited(fs, "C")
	if err := validateScopeFlags(f); err != nil {
		return nil, err
	}
	if f.detach {
		return c.SetSessionWorkspace(ctx, id, contract.SetSessionWorkspace{Detach: true})
	}
	dir, err := directory(f.dir)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return c.SetSessionWorkspace(ctx, id, contract.SetSessionWorkspace{Workspace: dir})
}

func validateScopeFlags(f scopeFlags) error {
	switch {
	case f.detach && f.dirSet:
		return fmt.Errorf("%w: choose --cd or --detach, not both", ErrUsage)
	case !f.detach && !f.dirSet:
		return fmt.Errorf("%w: pass --cd DIR or --detach", ErrUsage)
	case f.dirSet && strings.TrimSpace(f.dir) == "":
		return fmt.Errorf("%w: --cd requires a directory", ErrUsage)
	default:
		return nil
	}
}
