package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

const serviceHelp = `  models list [PROVIDER]
  models default [MODEL]
  models show|hide MODEL
  models soft-ceiling [--suggest | MODEL TOKENS]
      Use provider/model IDs. A ceiling of 0 resets it and -1 turns it off.
  providers list
  providers add [PROVIDER]
      Omit PROVIDER to read a custom provider as JSON from stdin.
      {"name":"Example","wire":"openai-responses","endpoint":"https://example.test/v1/responses","key_variable":"EXAMPLE_KEY","models":["model"]}
  providers key set|remove PROVIDER
      The set command reads the key from stdin.
  providers sign-in|sign-in-status PROVIDER
      Sign-in prints the browser URL, waits, then prints the outcome.
  mcp list
  mcp put
      Reads one server as JSON from stdin, e.g. {"name":"docs","url":"https://example.test/mcp"}.
  mcp remove|on|off|check SERVER
  mcp tool on|off SERVER TOOL
`

// maxServiceInputBytes matches the Daemon's configuration request limit.
const maxServiceInputBytes = 1 << 20

func serviceConfig(ctx context.Context, c *client.Client, args []string, in io.Reader, out io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("%w: expected a models, providers, or mcp command", errConfigUsage)
	}
	var result any
	var err error
	switch args[0] {
	case "models":
		result, err = configureModels(ctx, c, args[1:])
	case "providers":
		if args[1] == "sign-in" && len(args) == 3 {
			return signIn(ctx, c, args[2], out)
		}
		result, err = configureProviders(ctx, c, args[1:], in)
	case "mcp":
		result, err = configureMCP(ctx, c, args[1:], in)
	default:
		return fmt.Errorf("%w: expected a models, providers, or mcp command", errConfigUsage)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

func configureModels(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch args[0] {
	case "list":
		switch len(args) {
		case 1:
			catalog, err := c.Catalog(ctx, "")
			return map[string]any{"models": catalog.Models, "default_model": catalog.DefaultModel}, err
		case 2:
			return c.Provider(ctx, args[1])
		}
	case "default":
		switch len(args) {
		case 1:
			catalog, err := c.Catalog(ctx, "")
			return map[string]string{"default_model": catalog.DefaultModel}, err
		case 2:
			return serviceChanged(c.SetDefault(ctx, args[1]))
		}
	case "show", "hide":
		if len(args) == 2 {
			return serviceChanged(c.ShowModel(ctx, contract.ShowModel{Model: args[1], Shown: args[0] == "show"}))
		}
	case "soft-ceiling":
		return configureSoftCeiling(ctx, c, args[1:])
	}
	return nil, fmt.Errorf("%w: use models list, default, show, hide, or soft-ceiling", errConfigUsage)
}

func configureSoftCeiling(ctx context.Context, c *client.Client, args []string) (any, error) {
	switch {
	case len(args) == 0:
		return c.SoftCeilings(ctx)
	case len(args) == 1 && args[0] == "--suggest":
		return c.SuggestSoftCeilings(ctx)
	case len(args) == 2:
		tokens, err := strconv.Atoi(args[1])
		if err != nil {
			return nil, fmt.Errorf("%w: the soft ceiling must be an integer token count", errConfigUsage)
		}
		return serviceChanged(c.SetSoftCeiling(ctx, contract.SetSoftCeiling{Model: args[0], Tokens: tokens}))
	default:
		return nil, fmt.Errorf("%w: use models soft-ceiling [--suggest | MODEL TOKENS]", errConfigUsage)
	}
}

func configureProviders(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	switch args[0] {
	case "list":
		if len(args) == 1 {
			catalog, err := c.Catalog(ctx, "")
			return map[string][]contract.ProviderInfo{"providers": catalog.Providers}, err
		}
	case "add":
		return addServiceProvider(ctx, c, args[1:], in)
	case "key":
		return configureProviderKey(ctx, c, args[1:], in)
	case "sign-in-status":
		if len(args) == 2 {
			return c.SignInState(ctx, args[1])
		}
	}
	return nil, fmt.Errorf("%w: use providers list, add, key, sign-in, or sign-in-status", errConfigUsage)
}

func addServiceProvider(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	switch len(args) {
	case 0:
		provider, err := readServiceJSON[contract.NewProvider](in)
		if err != nil {
			return nil, err
		}
		return c.AddProvider(ctx, provider)
	case 1:
		return c.AddProvider(ctx, contract.NewProvider{ID: args[0]})
	default:
		return nil, fmt.Errorf("%w: use providers add [PROVIDER]", errConfigUsage)
	}
}

func signIn(ctx context.Context, c *client.Client, provider string, out io.Writer) error {
	// [LIVENESS] Keep the Daemon alive while the person completes sign-in in a browser.
	lease, err := c.Notices(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = lease.Close() }()
	state, err := c.SignIn(ctx, provider)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(state); err != nil {
		return err
	}
	if state.State == contract.SignInPending {
		state, err = waitForSignIn(ctx, c, provider)
		if err != nil {
			return err
		}
		state.URL = ""
		if err := enc.Encode(state); err != nil {
			return err
		}
	}
	if state.State != contract.SignInConnected {
		return errors.New("sign-in failed")
	}
	return nil
}

func waitForSignIn(ctx context.Context, c *client.Client, provider string) (contract.SignIn, error) {
	tick := time.NewTicker(time.Second)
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

func configureProviderKey(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%w: use providers key set|remove PROVIDER", errConfigUsage)
	}
	action, provider := args[0], args[1]
	switch action {
	case "set":
		data, err := readServiceInput(in)
		if err != nil {
			return nil, err
		}
		key := strings.TrimSpace(string(data))
		// [SECURITY] a provider key is one line and the error never quotes it.
		if key == "" || strings.ContainsAny(key, "\r\n") {
			return nil, fmt.Errorf("%w: expected a single key on stdin", errConfigUsage)
		}
		return serviceChanged(c.SetKey(ctx, provider, key))
	case "remove":
		return serviceChanged(c.RemoveKey(ctx, provider))
	default:
		return nil, fmt.Errorf("%w: use providers key set or remove", errConfigUsage)
	}
}

func configureMCP(ctx context.Context, c *client.Client, args []string, in io.Reader) (any, error) {
	command, operands := args[0], args[1:]
	switch command {
	case "list", "put":
		if len(operands) == 0 {
			return configureMCPCollection(ctx, c, command, in)
		}
	case "remove", "on", "off", "check":
		if len(operands) == 1 {
			return configureMCPServer(ctx, c, command, operands[0])
		}
	case "tool":
		return configureMCPTool(ctx, c, operands)
	}
	return nil, fmt.Errorf("%w: use mcp list, put, remove, on, off, tool, or check", errConfigUsage)
}

func configureMCPCollection(ctx context.Context, c *client.Client, command string, in io.Reader) (any, error) {
	if command == "list" {
		list, err := c.MCPServers(ctx)
		for i := range list.Servers {
			hideMCPConnection(&list.Servers[i])
		}
		return list, err
	}
	server, err := readServiceJSON[contract.MCPServer](in)
	if err != nil {
		return nil, err
	}
	return serviceMCPStatus(c.PutMCPServer(ctx, server))
}

func configureMCPServer(ctx context.Context, c *client.Client, command, server string) (any, error) {
	switch command {
	case "remove":
		return serviceChanged(c.RemoveMCPServer(ctx, server))
	case "check":
		info, err := c.CheckMCPServer(ctx, server)
		// [FAILURE-CLASS] the Daemon can answer successfully with a failed MCP connection.
		if err == nil && info.State == contract.MCPStateFailed {
			return nil, fmt.Errorf("MCP server %q failed to connect", server)
		}
		return serviceMCPStatus(info, err)
	default:
		disabled := command == "off"
		return serviceMCPStatus(c.ChangeMCPServer(ctx, server, contract.ChangeMCPServer{Disabled: &disabled}))
	}
}

func configureMCPTool(ctx context.Context, c *client.Client, args []string) (any, error) {
	const action, server, tool = 0, 1, 2
	if len(args) != tool+1 || (args[action] != "on" && args[action] != "off") {
		return nil, fmt.Errorf("%w: use mcp tool on|off SERVER TOOL", errConfigUsage)
	}
	change := contract.ChangeMCPServer{Tools: map[string]bool{args[tool]: args[action] == "on"}}
	return serviceMCPStatus(c.ChangeMCPServer(ctx, args[server], change))
}

func serviceMCPStatus(info contract.MCPServerInfo, err error) (any, error) {
	hideMCPConnection(&info)
	return info, err
}

func hideMCPConnection(info *contract.MCPServerInfo) {
	// [SECURITY] URLs and arguments can hold credentials, and connection errors can quote them.
	info.URL, info.Args, info.Error = "", nil, ""
}

func serviceChanged(err error) (any, error) {
	return map[string]bool{"ok": true}, err
}

func readServiceInput(in io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(in, maxServiceInputBytes+1))
	// [SECURITY] stdin can contain secrets, so underlying read errors stay private.
	if err != nil {
		return nil, errors.New("could not read configuration from stdin")
	}
	// [LIVENESS] limit the amount buffered from a piped input.
	if len(data) > maxServiceInputBytes {
		return nil, fmt.Errorf("%w: stdin exceeds 1 MiB", errConfigUsage)
	}
	return data, nil
}

func readServiceJSON[T any](in io.Reader) (T, error) {
	var zero T
	data, err := readServiceInput(in)
	if err != nil {
		return zero, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var value *T
	// [SECURITY] the decoder can quote unknown field names, so use a fixed error.
	if err := decoder.Decode(&value); err != nil || value == nil || decoder.Decode(new(any)) != io.EOF {
		return zero, fmt.Errorf("%w: expected one JSON object with recognized fields on stdin", errConfigUsage)
	}
	return *value, nil
}
