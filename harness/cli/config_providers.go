package cli

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// signInTick is how often the command asks whether the person has finished in
// the browser, which takes them many seconds.
const signInTick = time.Second

func providerOperations() []operation {
	return []operation{
		{
			path: "config providers list", effect: effectRead, out: object("providers"),
			summary: "Inspect provider connections.",
			note:    "Lists connection state without exposing keys.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) {
					catalog, err := c.Catalog(ctx, "")
					return map[string][]contract.ProviderInfo{"providers": catalog.Providers}, err
				})
			},
		},
		{
			path: "config providers add", args: []argument{optional("PROVIDER")}, effect: "edit", out: object("id name"), example: "anthropic",
			summary:  "Connect a catalog entry or add a custom endpoint.",
			note:     "Omit the provider name to read one provider definition from stdin as JSON.",
			describe: func(m *manual) { m.IO["stdin"] = "one JSON definition if PROVIDER omitted" },
			run:      addProvider,
		},
		{
			path: "config providers key", args: []argument{oneOf("ACTION", "set", "remove"), required("PROVIDER")},
			effect: "edit", out: ok(), example: "set anthropic < key.txt",
			summary:  "Set a key from stdin or remove a saved key.",
			note:     "Supply one nonempty line on stdin for set. Keep keys out of arguments.",
			describe: describeKey,
			run:      changeProviderKey,
		},
		signInOperation(),
		{
			path: "config providers sign-in-status", args: []argument{required("PROVIDER")}, effect: effectRead, out: object("state"), example: "chatgpt",
			summary: "Check a browser sign-in already in progress.",
			note:    "Returns not_found before sign-in starts. Check connections with config providers list.",
			run: func(ctx context.Context, in *input) error {
				return in.ask(ctx, func(c *client.Client) (any, error) { return c.SignInState(ctx, in.arg(0)) })
			},
		},
	}
}

func addProvider(ctx context.Context, in *input) error {
	provider := contract.NewProvider{ID: in.arg(0)}
	if provider.ID == "" {
		var err error
		if provider, err = readJSON[contract.NewProvider](in.stdin); err != nil {
			return err
		}
	}
	return in.ask(ctx, func(c *client.Client) (any, error) { return c.AddProvider(ctx, provider) })
}

// describeKey says what a command that sets or removes a key reads.
func describeKey(m *manual) {
	m.IO["stdin"] = map[string]string{"set": "one secret line", "remove": "none"}
}

func changeProviderKey(ctx context.Context, in *input) error {
	action, provider := in.arg(0), in.arg(1)
	if action == "remove" {
		return in.change(ctx, func(c *client.Client) error { return c.RemoveKey(ctx, provider) })
	}
	key, err := in.key()
	if err != nil {
		return err
	}
	return in.change(ctx, func(c *client.Client) error { return c.SetKey(ctx, provider, key) })
}

// key reads a key from stdin.
func (in *input) key() (string, error) {
	data, err := readInput(in.stdin)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	// [SECURITY] a key is one line and the error never quotes it.
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", usagef("expected a single key on stdin")
	}
	return key, nil
}

func signInOperation() operation {
	return operation{
		path: "config providers sign-in", args: []argument{required("PROVIDER")}, effect: "authenticate",
		out: output{
			shape: map[string]any{"default": "jsonl", "fields": []string{"state", "url"}, "optional": []string{"url"}},
			text:  "JSONL states. Check the final state and exit code.",
		},
		example: "chatgpt",
		summary: "Start a browser sign-in and wait for the result.",
		note:    "If the first state is pending, open its URL and wait for a second line. Keep sign-in URLs private.",
		run:     signIn,
	}
}

// signIn prints how a sign-in begins and, when a browser has to end it, how it
// ended.
func signIn(ctx context.Context, in *input) error {
	c, err := in.daemon(ctx)
	if err != nil {
		return err
	}
	provider := in.arg(0)
	// [LIVENESS] Keep the Daemon alive while the person completes sign-in in a browser.
	lease, err := c.Notices(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = lease.Close() }()
	state, err := c.SignIn(ctx, provider)
	if err := in.print(state, err); err != nil {
		return err
	}
	if state.State == contract.SignInPending {
		state, err = signInEnd(ctx, c, provider)
		state.URL = ""
		if err := in.print(state, err); err != nil {
			return err
		}
	}
	if state.State != contract.SignInConnected {
		return errors.New("sign-in failed")
	}
	return nil
}

// signInEnd waits until a sign-in is no longer pending.
func signInEnd(ctx context.Context, c *client.Client, provider string) (contract.SignIn, error) {
	tick := time.NewTicker(signInTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return contract.SignIn{}, ctx.Err()
		case <-tick.C:
			state, err := c.SignInState(ctx, provider)
			if err != nil || state.State != contract.SignInPending {
				return state, err
			}
		}
	}
}
