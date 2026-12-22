package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// scenarioFlags are the switches of config scenarios set. A switch left out
// keeps what s has.
func scenarioFlags(s *contract.NamedScenario) *flag.FlagSet {
	fs := flag.NewFlagSet("scenarios set", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&s.Context, "context", s.Context, "fresh, or fork to start from the conversation")
	fs.StringVar(&s.Model, "model", s.Model, "provider/model it runs on, or \"\" for the caller's")
	fs.StringVar(&s.Effort, "effort", s.Effort, "reasoning effort the model takes, or \"\" for the caller's")
	fs.StringVar(&s.Description, "description", s.Description, "one line that says when it fits")
	return fs
}

func configureScenarios(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch {
	case args[0] == "list" && len(args) == 1:
		return c.Scenarios(ctx)
	case args[0] == "set" && len(args) > 1:
		return setScenario(ctx, c, args[1], args[2:])
	case args[0] == "remove" && len(args) == 2:
		return removeScenario(ctx, c, args[1])
	}
	return nil, fmt.Errorf("%w: use scenarios list, set, or remove", ErrUsage)
}

// setScenario changes what a scenario presets, adds one of a new name, and
// brings back one that was removed.
func setScenario(ctx context.Context, c *client.Client, name string, args []string) (any, error) {
	s, known, err := findScenario(ctx, c, name)
	if err != nil {
		return nil, err
	}
	fs := scenarioFlags(&s)
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUsage, err)
	}
	if fs.NArg() > 0 || !known && fs.NFlag() == 0 {
		return nil, fmt.Errorf("%w: use scenarios set NAME with --model, --effort, --context or --description", ErrUsage)
	}
	s.Disabled = false
	return serviceChanged(c.SetScenario(ctx, s))
}

// findScenario is the scenario of a name as it stands, or an empty one of that
// name when there is none.
func findScenario(ctx context.Context, c *client.Client, name string) (s contract.NamedScenario, known bool, err error) {
	list, err := c.Scenarios(ctx)
	if err != nil {
		return contract.NamedScenario{}, false, err
	}
	for _, s := range list.Scenarios {
		if s.Name == name {
			return s, true, nil
		}
	}
	return contract.NamedScenario{Name: name}, false, nil
}

// removeScenario takes the person's scenario away, and disables one the
// harness names itself, which would be back otherwise.
func removeScenario(ctx context.Context, c *client.Client, name string) (any, error) {
	s, known, err := findScenario(ctx, c, name)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, fmt.Errorf("%w: there is no scenario %s", ErrUsage, name)
	}
	return serviceChanged(c.SetScenario(ctx, contract.NamedScenario{Name: name, Disabled: s.BuiltIn}))
}
