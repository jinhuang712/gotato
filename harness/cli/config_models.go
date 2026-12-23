package cli

import (
	"context"
	"flag"
	"strconv"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func modelOperations() []operation {
	return []operation{
		{
			path: "config models list", args: []argument{optional("PROVIDER")}, effect: effectRead, out: object("models"),
			summary: "List offered models or one provider's catalog.",
			note:    "With a provider, the result also identifies the provider.",
			run:     listModels,
		},
		{
			path: "config models default", args: []argument{optional("MODEL")}, effect: effectConditional, out: fieldsOrOK("default_model"),
			summary:  "Read or change the default model.",
			note:     "Omit MODEL to read. Passing a provider/model changes the default.",
			describe: readsWithoutModel,
			run:      defaultModel,
		},
		showOperation("show", "Include a model in the picker.", "Use provider/model from config models list PROVIDER."),
		showOperation("hide", "Hide a model from the picker.", "Use provider/model from config models list PROVIDER. Verify with config models list."),
		softCeilingOperation(),
	}
}

func readsWithoutModel(m *manual) {
	m.IO["effect"] = map[string]string{"without_model": "read", "with_model": "edit"}
}

func listModels(ctx context.Context, in *input) error {
	return in.ask(ctx, func(c *client.Client) (any, error) {
		if provider := in.arg(0); provider != "" {
			return c.Provider(ctx, provider)
		}
		catalog, err := c.Catalog(ctx, "")
		return map[string]any{"models": catalog.Models, "default_model": catalog.DefaultModel}, err
	})
}

func defaultModel(ctx context.Context, in *input) error {
	if model := in.arg(0); model != "" {
		return in.change(ctx, func(c *client.Client) error { return c.SetDefault(ctx, model) })
	}
	return in.ask(ctx, func(c *client.Client) (any, error) {
		catalog, err := c.Catalog(ctx, "")
		return map[string]string{"default_model": catalog.DefaultModel}, err
	})
}

// showOperation is config models show, or hide.
func showOperation(name, summary, note string) operation {
	return operation{
		path: "config models " + name, args: []argument{required("MODEL")}, effect: "edit", out: ok(), example: `"$model"`,
		summary: summary, note: note,
		run: func(ctx context.Context, in *input) error {
			shown := contract.ShowModel{Model: in.arg(0), Shown: name == "show"}
			return in.change(ctx, func(c *client.Client) error { return c.ShowModel(ctx, shown) })
		},
	}
}

func softCeilingOperation() operation {
	const name = "suggest"
	var suggest bool
	return operation{
		path: "config models soft-ceiling", form: "[--suggest | MODEL TOKENS]",
		args: []argument{{Name: "MODEL TOKENS", Type: typePair, Count: countMay}},
		flags: func(f *flag.FlagSet) {
			f.BoolVar(&suggest, name, false, "Estimate thresholds from prior compactions")
		},
		effect: effectConditional, out: fieldsOrOK("models"), example: "--suggest",
		summary: "Inspect or change compaction thresholds.",
		note:    "No arguments lists thresholds. --suggest reads prior compactions. MODEL TOKENS writes a threshold. Use 0 to reset or -1 to disable.",
		describe: func(m *manual) {
			readsWithoutModel(m)
			m.option(name).Default = nil
			m.Rules = map[string]any{"exclusive": [][]string{{"--" + name, "MODEL TOKENS"}}}
		},
		run: func(ctx context.Context, in *input) error {
			switch model := in.arg(0); {
			case suggest && model != "":
				return usagef("choose --suggest or a model")
			case model != "":
				return setSoftCeiling(ctx, in)
			case suggest:
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.SuggestSoftCeilings(ctx) })
			}
			return in.ask(ctx, func(c *client.Client) (any, error) { return c.SoftCeilings(ctx) })
		},
	}
}

func setSoftCeiling(ctx context.Context, in *input) error {
	tokens, err := strconv.Atoi(in.arg(1))
	if err != nil {
		// [SECURITY] the word is not shown, since it can be a key in the wrong place.
		return usagef("the soft ceiling must be an integer token count")
	}
	return in.change(ctx, func(c *client.Client) error {
		return c.SetSoftCeiling(ctx, contract.SetSoftCeiling{Model: in.arg(0), Tokens: tokens})
	})
}
