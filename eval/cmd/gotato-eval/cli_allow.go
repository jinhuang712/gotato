package main

import (
	"path/filepath"
	"slices"
	"strings"
)

// cliAllowed admits the CLI surfaces the fixture can exercise. The executable
// itself is the trusted test subject.
func cliAllowed(args []string, workspace, scenario string) bool {
	args = cliWords(args)
	if len(args) == 0 {
		return scenario != "keymap"
	}
	if cliAllowedHelp(args) {
		return true
	}

	if scenario == "keymap" && !slices.Contains([]string{"config", "version", "--version"}, args[0]) {
		return false
	}
	switch args[0] {
	case "daemon", "--open-session", "run":
		return false
	case "status", "version", "--version":
		return len(args) == 1
	case "config":
		return cliAllowedConfig(args[1:], scenario)
	case "workspace", "task":
		return len(args) == 1 || slices.Equal(args[1:], []string{"list"})
	case "session":
		return cliAllowedSession(args[1:], workspace)
	}
	return cliRunFlags.allowed(args, workspace)
}

func cliAllowedHelp(args []string) bool {
	switch args[0] {
	case "help", "--help", "-h":
		return true
	}

	// [SECURITY] Help is safe for known topics only. A trailing --help can
	// otherwise be an operand of a command that opens a window or connects.
	help := args
	if len(help) > 1 && help[len(help)-1] == "--json" {
		help = help[:len(help)-1]
	}
	if len(help) > 1 && slices.Contains([]string{"-h", "--help"}, help[len(help)-1]) {
		switch strings.Join(help[:len(help)-1], " ") {
		case "session", "session list", "session show", "session events", "session context", "session message",
			"config", "config list", "config get", "config set", "config reset",
			"config models", "config providers", "config mcp", "status", "version", "workspace", "task":
			return true
		}
	}
	return false
}

func cliAllowedConfig(args []string, scenario string) bool {
	switch len(args) {
	case 0:
		return true
	case 1:
		return slices.Contains([]string{"list", "models", "providers", "mcp"}, args[0])
	}
	switch args[0] {
	case "get":
		return len(args) == 2 && cliKeymapKey(args[1])
	case "reset":
		// [CONTRACT] Only the keymap task owns preference writes.
		return scenario == "keymap" && !slices.ContainsFunc(args[1:], func(s string) bool { return !cliKeymapKey(s) })
	case "set":
		return scenario == "keymap" && cliKeymapPairs(args[1:])
	}
	return false
}

func cliKeymapKey(s string) bool {
	return s == "keymap" || strings.HasPrefix(s, "keymap.")
}

func cliKeymapPairs(args []string) bool {
	if len(args)%2 != 0 {
		return false
	}
	for i := 0; i < len(args); i += 2 {
		if !cliKeymapKey(args[i]) {
			return false
		}
	}
	return true
}

func cliAllowedSession(args []string, workspace string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "list":
		return cliListFlags.allowed(args[1:], workspace)
	case "show", "context":
		return len(args) == 2
	case "events", "message":
		return len(args) >= 2
	}
	return false
}

type cliFlagRules struct {
	switches, values []string
	allowText        bool
}

var cliRunFlags = cliFlagRules{
	switches:  []string{"json", "continue", "c", "fork", "temporary", "dry-run", "h", "help"},
	values:    []string{"format", "resume", "r", "title", "timeout", "cd", "C", "prompts", "prompt-file", "output-last-message", "o"},
	allowText: true,
}

var cliListFlags = cliFlagRules{
	switches: []string{"json", "yaml", "markdown", "h", "help"},
	values:   []string{"limit", "search", "dir"},
}

// [SECURITY] Files and directories are limited to the synthetic workspace.
// A provider or desktop flag never passes through the direct-run path.
func (rules cliFlagRules) allowed(args []string, workspace string) bool {
	for len(args) > 0 {
		token := args[0]
		args = args[1:]
		if cliPromptToken(token) {
			return rules.allowText
		}
		name, set := cliFlagName(token)
		if slices.Contains(rules.switches, name) {
			continue
		}
		if !slices.Contains(rules.values, name) {
			return false
		}
		var value string
		value, args = cliFlagOperand(set, args)
		if !cliAllowedFlagValue(name, value, workspace) {
			return false
		}
	}
	return true
}

func cliPromptToken(token string) bool {
	return token == "--" || token == "-" || !strings.HasPrefix(token, "-")
}

func cliFlagName(token string) (name, set string) {
	token = strings.TrimPrefix(strings.TrimPrefix(token, "-"), "-")
	name, _, _ = strings.Cut(token, "=")
	return name, token[len(name):]
}

func cliFlagOperand(assigned string, args []string) (string, []string) {
	if assigned != "" {
		return strings.TrimPrefix(assigned, "="), args
	}
	if len(args) == 0 {
		return "", args
	}
	return args[0], args[1:]
}

func cliAllowedFlagValue(name, value, workspace string) bool {
	switch name {
	case "cd", "C", "dir":
		return cliPathIs(value, workspace, ".")
	case "prompts", "prompt-file":
		return value == "-"
	case "output-last-message", "o":
		return cliPathIs(value, workspace, "answer.txt")
	}
	return true
}

func cliPathIs(value, workspace, within string) bool {
	if filepath.IsAbs(value) {
		return filepath.Clean(value) == filepath.Join(workspace, within)
	}
	return value != "" && filepath.Clean(value) == within
}
