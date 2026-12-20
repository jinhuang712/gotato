package cli

import (
	"flag"
	"fmt"
	"slices"
	"strings"
)

func (cmd Command) usageHelp(args []string) string {
	if len(args) > 0 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		args = args[1:]
	}
	// [SECURITY] Links use canonical command words and never include operands.
	var closest []string
	for _, op := range cmd.operations() {
		path := strings.Fields(op.Path)
		match := 0
		for match < min(len(args), len(path)) && path[match] == args[match] {
			match++
		}
		if match > len(closest) {
			closest = path[:match]
		}
	}
	words := append([]string{"gotato"}, closest...)
	return strings.Join(append(words, "--help"), " ")
}

type outputUsageError struct {
	path, selector string
	suggest        []string
}

func (e *outputUsageError) Error() string {
	return fmt.Sprintf("%s: gotato %s already returns JSON. Omit %s.", ErrUsage, e.path, e.selector)
}

func (e *outputUsageError) Unwrap() error { return ErrUsage }

func (cmd Command) outputUsage(args []string) error {
	if !slices.ContainsFunc(args, isOutputSelector) {
		return nil
	}
	for _, op := range cmd.operations() {
		path := strings.Fields(op.Path)
		if len(path) > 0 && len(args) >= len(path) && slices.Equal(args[:len(path)], path) {
			return queryOutputUsage(op.Path, args[len(path):])
		}
	}
	return nil
}

func queryOutputUsage(path string, operands []string) error {
	var flags *flag.FlagSet
	var suggest []string
	scan := operands
	suggestBare := len(operands) == 1
	switch path {
	case "session list":
		flags = new(sessionOperands).flags("list")
	case "session events":
		suggestBare = false
		flags = new(sessionOperands).flags("events")
		if len(scan) > 0 && !isOutputSelector(scan[0]) {
			scan = scan[1:] // The ID precedes options.
		}
	case "session show", "session context", "config get", "config mcp check", "config providers sign-in-status":
		suggestBare = false
	case "status", "version", "task list", "workspace list", "config list", "config models list", "config providers list", "config mcp list":
	case "config models default", "config models soft-ceiling":
		suggestBare = false
		suggest = modelQuerySuggestion(path, operands)
		if suggest == nil {
			return nil
		}
	default:
		return nil
	}
	selector := outputSelector(scan, flags)
	if selector == "" {
		return nil
	}
	// [SECURITY] A suggestion can only contain canonical query words and options.
	if suggestBare {
		suggest = strings.Fields(path)
	}
	return &outputUsageError{path: path, selector: selector, suggest: suggest}
}

func modelQuerySuggestion(path string, operands []string) []string {
	// [CONTRACT] Keep the read forms and leave mixed commands with a MODEL to their write handlers.
	switch {
	case len(operands) == 1:
		return strings.Fields(path)
	case path == "config models soft-ceiling" && len(operands) == 2 && slices.Contains(operands, "--suggest"):
		return append(strings.Fields(path), "--suggest")
	default:
		return nil
	}
}

func outputSelector(args []string, flags *flag.FlagSet) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if isOutputSelector(arg) {
			return arg
		}
		// [CONTRACT] Known list and event switches take operands, which can look like switches.
		if flags != nil && strings.HasPrefix(arg, "-") && !strings.Contains(arg, "=") && flags.Lookup(strings.TrimLeft(arg, "-")) != nil {
			i++
		}
	}
	return ""
}

func isOutputSelector(arg string) bool {
	return arg == "--json" || arg == "--yaml" || arg == "--markdown"
}
