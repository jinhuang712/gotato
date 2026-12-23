package cli

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func experimentalOperation() operation {
	return operation{
		path: "config experimental", form: "[get | set FLAG VALUE]", args: []argument{optional("ACTION"), optional("FLAG"), optional("VALUE")},
		effect: effectConditional, out: object("flags problems?"), example: "set remember true",
		summary:  "Read or toggle experimental Daemon features.",
		note:     "Omit arguments or pass get to read. Pass set remember true|false to toggle /remember and the remember tool.",
		describe: func(m *manual) { m.IO["effect"] = map[string]string{"get": "read", "set": "edit"} },
		run:      experimental,
	}
}

func experimental(ctx context.Context, in *input) error {
	action, name, value := in.arg(0), in.arg(1), in.arg(2)
	switch {
	case (action == "" || action == "get") && name == "":
		return in.ask(ctx, func(c *client.Client) (any, error) { return c.Experimental(ctx) })
	case action != "set" || value == "":
		return usagef("use config experimental [get | set remember true|false]")
	case name != "remember":
		return usagef("unknown experimental flag %q (available: remember)", name)
	}
	on, err := parseToggle(value)
	if err != nil {
		return err
	}
	return in.ask(ctx, func(c *client.Client) (any, error) {
		return c.SetExperimental(ctx, contract.SetExperimental{Remember: &on})
	})
}

func parseToggle(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "on", "1":
		return true, nil
	case "false", "off", "0":
		return false, nil
	default:
		return false, usagef("expected true or false, got %q", raw)
	}
}
