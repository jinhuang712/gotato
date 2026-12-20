package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/cli"
	"github.com/jinhuang712/gotato/harness/local"
)

const preferenceHelp = `Window preferences (applied on next launch)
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

Examples:
  gotato config set theme dark zoom 1.25
  gotato config get keymap
  gotato config set keymap.new_conversation CmdOrCtrl+Shift+N
  gotato config set keymap.send CmdOrCtrl+Enter keymap.follow_up Enter
  gotato config reset keymap
`

func preferences(home string, args []string) (any, error) {
	path := filepath.Join(local.DirsOf(home).Data, prefsFile)
	result, err := windowConfig(path, args[0], args[1:])
	if errors.Is(err, window.ErrInvalidSetting) {
		return nil, fmt.Errorf("%w: %w", cli.ErrUsage, err)
	}
	return result, err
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
			return map[string]bool{"ok": true}, window.Configure(path, nil, args...)
		}
	case "set":
		return setPreferences(path, args)
	}
	return nil, cli.ErrUsage
}

func setPreferences(path string, args []string) (any, error) {
	if len(args) == 0 || len(args)%2 != 0 {
		return nil, cli.ErrUsage
	}
	edits := make(map[string]string)
	for i := 0; i < len(args); i += 2 {
		edits[args[i]] = args[i+1]
	}
	return map[string]bool{"ok": true}, window.Configure(path, edits)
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
		return nil, fmt.Errorf("%w: unknown setting %q", cli.ErrUsage, key)
	}
	return group, nil
}
