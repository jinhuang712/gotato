package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// scenarioFlags are the switches of config scenarios set.
func scenarioFlags(s *contract.Scenario) *flag.FlagSet {
	fs := flag.NewFlagSet("scenarios set", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&s.Context, "context", "", "fresh, or fork to start from the conversation")
	fs.StringVar(&s.Model, "model", "", "provider/model it runs on")
	fs.StringVar(&s.Effort, "effort", "", "reasoning effort the model takes")
	fs.StringVar(&s.Description, "description", "", "one line that says when it fits")
	return fs
}

func configureScenarios(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch {
	case args[0] == "list" && len(args) == 1:
		return c.Scenarios(ctx)
	case args[0] == "set" && len(args) > 1:
		stated := contract.NamedScenario{Name: args[1]}
		fs := scenarioFlags(&stated.Scenario)
		if err := fs.Parse(args[2:]); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUsage, err)
		}
		if fs.NArg() > 0 {
			return nil, fmt.Errorf("%w: use scenarios set NAME [flags]", ErrUsage)
		}
		return serviceChanged(c.SetScenario(ctx, stated))
	case args[0] == "remove" && len(args) == 2:
		return removeScenario(ctx, c, args[1])
	}
	return nil, fmt.Errorf("%w: use scenarios list, set, or remove", ErrUsage)
}

// removeScenario takes the person's scenario away, and disables one the
// harness names itself, which would be back otherwise.
func removeScenario(ctx context.Context, c *client.Client, name string) (any, error) {
	list, err := c.Scenarios(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range list.Scenarios {
		if s.Name != name {
			continue
		}
		return serviceChanged(c.SetScenario(ctx, contract.NamedScenario{Name: name, Disabled: s.BuiltIn}))
	}
	return nil, fmt.Errorf("%w: there is no scenario %s", ErrUsage, name)
}
