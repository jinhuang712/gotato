package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func configureExperimental(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "get"):
		return c.Experimental(ctx)
	case len(args) == 3 && args[0] == "set":
		return setExperimentalFlag(ctx, c, args[1], args[2])
	default:
		return nil, fmt.Errorf("%w: use config experimental [get | set remember true|false]", ErrUsage)
	}
}

func setExperimentalFlag(ctx context.Context, c *client.Client, name, raw string) (any, error) {
	if name != "remember" {
		return nil, fmt.Errorf("%w: unknown experimental flag %q (available: remember)", ErrUsage, name)
	}
	val, err := parseToggleBool(raw)
	if err != nil {
		return nil, err
	}
	return c.SetExperimental(ctx, contract.SetExperimental{Remember: &val})
}

func parseToggleBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "on", "1":
		return true, nil
	case "false", "off", "0":
		return false, nil
	default:
		return false, fmt.Errorf("%w: expected true or false, got %q", ErrUsage, raw)
	}
}
