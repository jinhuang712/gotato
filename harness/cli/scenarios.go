package cli

import (
	"context"
	"flag"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func scenarioOperations() []operation {
	return []operation{
		{
			path: "config scenarios list", effect: effectRead, out: object("scenarios"),
			summary: "Inspect the kinds of work a session is spawned for.",
			note:    "Without a preset, a scenario runs on the model and effort of the session that spawns it.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.Scenarios(ctx) })
			},
		},
		setScenarioOperation(),
		{
			path: "config scenarios remove", args: []argument{required("NAME")}, effect: "remove", out: ok(), example: "translate",
			summary: "Take a scenario away.",
			note:    "A built-in scenario is disabled. Use config scenarios set to bring it back.",
			run: func(ctx context.Context, in *input) error {
				return in.change(ctx, func(c *client.Client) error { return removeScenario(ctx, c, in.arg(0)) })
			},
		},
	}
}

func setScenarioOperation() operation {
	var preset contract.NamedScenario
	return operation{
		path: "config scenarios set", form: "NAME [flags]", args: []argument{required("NAME")},
		flags: func(f *flag.FlagSet) {
			f.StringVar(&preset.Context, "context", "", "fresh, or fork to start from the conversation")
			f.StringVar(&preset.Model, "model", "", "provider/model it runs on, or \"\" for the caller's")
			f.StringVar(&preset.Effort, "effort", "", "reasoning effort the model takes, or \"\" for the caller's")
			f.StringVar(&preset.Description, "description", "", "one line that says when it fits")
		},
		effect: "edit", out: ok(), example: `code-review --model "$model" --effort high`,
		summary: "Preset the context, model and effort of a scenario, or add one.",
		note:    `A flag left out keeps its value. Use "" to clear one. The next spawn uses it.`,
		run: func(ctx context.Context, in *input) error {
			return in.change(ctx, func(c *client.Client) error { return setScenario(ctx, c, in, preset) })
		},
	}
}

// setScenario changes what a scenario presets, adds one of a new name, and
// brings back one that was removed. What preset was not given stays as it is.
func setScenario(ctx context.Context, c *client.Client, in *input, preset contract.NamedScenario) error {
	s, known, err := findScenario(ctx, c, in.arg(0))
	if err != nil {
		return err
	}
	if !known && in.flags.NFlag() == 0 {
		return usagef("a new scenario needs --model, --effort, --context or --description")
	}
	for name, field := range map[string]struct{ of, from *string }{
		"context":     {&s.Context, &preset.Context},
		"model":       {&s.Model, &preset.Model},
		"effort":      {&s.Effort, &preset.Effort},
		"description": {&s.Description, &preset.Description},
	} {
		if in.given(name) {
			*field.of = *field.from
		}
	}
	s.Disabled = false
	return c.SetScenario(ctx, s)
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
func removeScenario(ctx context.Context, c *client.Client, name string) error {
	s, known, err := findScenario(ctx, c, name)
	if err != nil {
		return err
	}
	if !known {
		return usagef("there is no scenario %s", name)
	}
	return c.SetScenario(ctx, contract.NamedScenario{Name: name, Disabled: s.BuiltIn})
}
