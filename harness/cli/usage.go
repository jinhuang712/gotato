package cli

import (
	"fmt"
	"slices"
	"strings"
)

// usageHelp is the command that shows the manual closest to args.
//
// [SECURITY] it has the words of an operation's path alone, and never what was given, which can be a key.
func (cmd Command) usageHelp(args []string) string {
	if len(args) > 0 && isHelp(args[0]) {
		args = args[1:]
	}
	var closest []string
	for _, op := range cmd.operations() {
		path := strings.Fields(op.path)
		match := 0
		for match < min(len(args), len(path)) && path[match] == args[match] {
			match++
		}
		if match > len(closest) {
			closest = path[:match]
		}
	}
	return strings.Join(slices.Concat([]string{"gotato"}, closest, []string{"--help"}), " ")
}

// outputUsageError refuses a flag that asks a query for the form it has
// anyway.
type outputUsageError struct {
	path, selector string
	// suggest is the query without the flag, or nil when it holds more than
	// words of the program.
	suggest []string
}

func (e *outputUsageError) Error() string {
	return fmt.Sprintf("%s: gotato %s already returns JSON. Omit %s.", ErrUsage, e.path, e.selector)
}

func (*outputUsageError) Unwrap() error { return ErrUsage }

// outputAdvice is the error for words that a query refused only for a flag of
// the form it prints in, and nil when more is wrong with them.
func (op operation) outputAdvice(given []string) error {
	at := slices.IndexFunc(given, func(word string) bool { return word == "--json" || word == "--yaml" || word == "--markdown" })
	if at < 0 {
		return nil
	}
	rest := slices.Delete(slices.Clone(given), at, at+1)
	in, err := op.read(rest)
	if err != nil || !op.reads(in) {
		return nil
	}
	advice := &outputUsageError{path: op.path, selector: given[at]}
	// [SECURITY] what is suggested holds names of flags, and never what the person gave them.
	bare := !slices.ContainsFunc(rest, func(word string) bool { return strings.Contains(word, "=") })
	if bare && len(in.args) == 0 && in.flags.NFlag() == len(rest) {
		advice.suggest = append(strings.Fields(op.path), rest...)
	}
	return advice
}

// reads reports whether the operation changes nothing with this input.
func (op operation) reads(in *input) bool {
	return op.effect == effectRead || op.effect == effectConditional && len(in.args) == 0
}
