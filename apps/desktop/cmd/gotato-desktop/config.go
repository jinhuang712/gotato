package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/local"
)

var errConfigUsage = errors.New("invalid arguments")

const configHelp = `Usage: gotato config COMMAND

Window preferences (applied on next launch)
  list                         Print effective preferences as JSON
  get KEY                      Read a setting or a group (keymap, cards)
  set KEY VALUE [KEY VALUE...] Save changes together
  reset KEY [KEY...]           Restore defaults (also keymap or cards)

  theme        system | light | dark
  text_size    small | default | large
  zoom         0.8 | 0.9 | 1 | 1.1 | 1.25 | 1.5 | 1.75 | 2
  detail       brief | default | verbose
  wrap_code, suggest_size, side_fit    true | false
  side_group   folder | date | none
  side_sort    recent | created | name
  side_show    all | running | 7days | 30days
  side_size    full | compact | minimal
  cards.NAME   sidebar.small, sidebar.medium, sidebar.large,
               composer.small or composer.large
  cards.order  all card names, comma-separated in display order
  keymap.ACTION  chord, or an empty string to unbind

Models, providers and MCP servers (shared with the Daemon)
` + serviceHelp + `
Examples:
  gotato config set theme dark zoom 1.25
  gotato config get keymap
  gotato config set keymap.new_conversation CmdOrCtrl+Shift+N
  gotato config set keymap.send CmdOrCtrl+Enter keymap.follow_up Enter
  gotato config reset keymap
  gotato config models list
  gotato config mcp off docs
`

func runConfig(ctx context.Context, home string, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		_, err := fmt.Fprint(out, configHelp)
		return err
	}
	switch args[0] {
	case "models", "providers", "mcp":
		if len(args) == 1 || isHelp(args[1]) {
			_, err := fmt.Fprint(out, configHelp)
			return err
		}
		c, err := client.Connect(ctx, connectConfig(home, ""))
		if err != nil {
			return err
		}
		return serviceConfig(ctx, c, args, in, out)
	}
	path := filepath.Join(local.DirsOf(home).Data, prefsFile)
	result, err := windowConfig(path, args[0], args[1:])
	if errors.Is(err, window.ErrInvalidSetting) {
		return fmt.Errorf("%w: %w", errConfigUsage, err)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

func windowConfig(path, command string, args []string) (any, error) {
	switch command {
	case "list":
		if len(args) == 0 {
			return window.Settings(path)
		}
	case "get":
		if len(args) == 1 {
			return readSetting(path, args[0])
		}
	case "reset":
		if len(args) > 0 {
			return serviceChanged(window.Configure(path, nil, args...))
		}
	case "set":
		return setPreferences(path, args)
	}
	return nil, errConfigUsage
}

func setPreferences(path string, args []string) (any, error) {
	if len(args) == 0 || len(args)%2 != 0 {
		return nil, errConfigUsage
	}
	edits := make(map[string]string)
	for i := 0; i < len(args); i += 2 {
		edits[args[i]] = args[i+1]
	}
	return serviceChanged(window.Configure(path, edits))
}

func readSetting(path, key string) (any, error) {
	values, err := window.Settings(path)
	if err != nil {
		return nil, err
	}
	if v, ok := values[key]; ok {
		return v, nil
	}
	group := make(map[string]any)
	for name, v := range values {
		if id, ok := strings.CutPrefix(name, key+"."); ok {
			group[id] = v
		}
	}
	if len(group) == 0 {
		return nil, fmt.Errorf("%w: unknown setting %q", errConfigUsage, key)
	}
	return group, nil
}

func isHelp(arg string) bool { return arg == "--help" || arg == "-h" || arg == "help" }
