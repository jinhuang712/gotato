package main

import (
	"path/filepath"
	"slices"
	"strings"
)

// cliCall is what follows a command an operator asks for, and the fixture it
// would run in.
type cliCall struct {
	args                []string
	workspace, scenario string
}

// cliCommands are the first words that the CLI takes for a command, each with
// what the fixture admits of it.
var cliCommands = map[string]func(cliCall) bool{
	"config":    cliAllowedConfig,
	"daemon":    cliRefused,
	"rules":     cliRefused,
	"run":       cliRefused,
	"schedule":  cliAllowedList,
	"session":   cliAllowedSession,
	"status":    cliAllowedAlone,
	"task":      cliAllowedList,
	"version":   cliAllowedAlone,
	"--version": cliAllowedAlone,
	"workspace": cliAllowedList,
}

func cliRefused(cliCall) bool { return false }

func cliAllowedAlone(call cliCall) bool { return len(call.args) == 0 }

func cliAllowedList(call cliCall) bool {
	return len(call.args) == 0 || slices.Equal(call.args, []string{"list"})
}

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
	if allowed, known := cliCommands[args[0]]; known {
		return allowed(cliCall{args: args[1:], workspace: workspace, scenario: scenario})
	}
	words, ok := cliRunFlags.after(args, workspace)
	return ok && (len(words) == 0 || cliIsPrompt(words))
}

func cliAllowedHelp(args []string) bool {
	if args[0] == "help" || cliIsHelp(args[0]) {
		return true
	}

	// [SECURITY] Help is safe for known topics only. A trailing --help can otherwise be an operand of a command that opens a window or connects.
	help := cliWithoutJSON(args)
	if len(help) > 1 && cliIsHelp(help[len(help)-1]) {
		switch strings.Join(help[:len(help)-1], " ") {
		case "session", "session list", "session show", "session events", "session context", "session message",
			"config", "config list", "config get", "config set", "config reset",
			"config models", "config providers", "config mcp", "status", "version", "workspace", "task",
			"schedule", "schedule list", "schedule cancel":
			return true
		}
	}
	return false
}

func cliAllowedConfig(call cliCall) bool {
	args, keymap := call.args, call.scenario == "keymap"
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
		return keymap && !slices.ContainsFunc(args[1:], func(s string) bool { return !cliKeymapKey(s) })
	case "set":
		return keymap && cliKeymapPairs(args[1:])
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

func cliAllowedSession(call cliCall) bool {
	args := call.args
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "list":
		words, ok := cliListFlags.after(args[1:], call.workspace)
		return ok && len(words) == 0
	case "show", "context":
		return len(args) == 2
	case "events", "message":
		return len(args) >= 2
	}
	return false
}

// cliFlagRules are the flags the fixture admits: those that stand alone, and
// those that take a value.
type cliFlagRules struct{ switches, values []string }

var cliRunFlags = cliFlagRules{
	switches: []string{"json", "continue", "c", "fork", "temporary", "dry-run", "h", "help"},
	values:   []string{"format", "resume", "r", "title", "timeout", "cd", "C", "prompts", "prompt-file", "output-last-message", "o"},
}

var cliListFlags = cliFlagRules{
	switches: []string{"json", "yaml", "markdown", "h", "help"},
	values:   []string{"limit", "search", "dir"},
}

// after is what follows the flags args begins with, from the first word that is
// no flag, and whether the fixture admits each of them.
// [SECURITY] Files and directories are limited to the synthetic workspace. A provider or desktop flag never passes through the direct-run path.
func (rules cliFlagRules) after(args []string, workspace string) (words []string, ok bool) {
	for len(args) > 0 {
		token := args[0]
		if cliPromptToken(token) {
			return args, true
		}
		args = args[1:]
		name, set := cliFlagName(token)
		if slices.Contains(rules.switches, name) {
			continue
		}
		if !slices.Contains(rules.values, name) {
			return nil, false
		}
		var value string
		value, args = cliFlagOperand(set, args)
		if !cliAllowedFlagValue(name, value, workspace) {
			return nil, false
		}
	}
	return nil, true
}

// cliIsPrompt reports whether words, which are not empty, are a prompt and
// nothing else. No command has a space in its name, so a first word with one is a
// prompt whatever follows it, such as a flag that the CLI then refuses.
func cliIsPrompt(words []string) bool {
	// [SECURITY] a word with others after it may be a command that the guard does not know, which could reach past the fixture.
	return words[0] == "--" || strings.Contains(words[0], " ") || len(words) == 1 && cliCommands[words[0]] == nil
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
