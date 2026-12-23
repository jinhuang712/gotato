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

// preferenceHelp is what the help of gotato config says of the window's settings.
func preferenceHelp() string {
	return `Window preferences (applied on next launch)
` + window.SettingsHelp() + `
Examples:
  gotato config set theme dark zoom 1.25
  gotato config get keymap
  gotato config set keymap.new_conversation CmdOrCtrl+Shift+N
  gotato config set keymap.send CmdOrCtrl+Enter keymap.follow_up Enter
  gotato config reset keymap
`
}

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
