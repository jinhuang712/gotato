package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/client"
)

// operation is one command of the program, and all that the program knows of
// it: how its words are read, what it does, and what its manual says. The
// groups, the index and the advice about a wrong use are read from the list of
// them.
type operation struct {
	// path is the words that name it, such as "session fork".
	path string
	args []argument
	// form is what follows the path in the usage line. It is written from args
	// when it is empty, which says nothing of the flags.
	form string
	// flags adds the flags it takes; nil takes none.
	flags                  func(f *flag.FlagSet)
	effect                 string
	out                    output
	summary, note, example string
	// offline says it reaches no Daemon.
	offline bool
	// describe adds to the manual what only this operation has to say; nil for
	// most.
	describe func(m *manual)
	// run does the work. The words were read before it is called. It checks
	// what else can be wrong with them before it asks for the Daemon, which
	// may start one.
	run func(ctx context.Context, in *input) error
}

// The effects that the program itself reads. The others are words for the
// reader of a manual.
const (
	effectRead = "read"
	// effectConditional reads with no operand and changes with some.
	effectConditional = "conditional"
)

// argument is one operand, or a pair of them, by its place.
type argument struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Count   string   `json:"count"`
	Choices []string `json:"choices,omitempty"`
	// free says it may begin with a dash, as a title does. An ID that does is
	// a flag in the wrong place.
	free bool
}

// How often an argument is given.
const (
	countOne  = "1"
	countMay  = "?"
	countSome = "+"
	countAny  = "*"
)

// The types of an argument that are read in a way of their own.
const (
	// typePair is two words at once.
	typePair = "pair"
	// typeText is every word after the flags.
	typeText = "text"
)

func required(name string) argument { return argument{Name: name, Type: "string", Count: countOne} }
func optional(name string) argument { return argument{Name: name, Type: "string", Count: countMay} }

// words is a required argument in the person's own words, or a name that
// another program gave.
func words(name string) argument {
	return argument{Name: name, Type: "string", Count: countOne, free: true}
}

func oneOf(name string, choices ...string) argument {
	return argument{Name: name, Type: "string", Count: countOne, Choices: choices}
}

// form is the argument as a usage line shows it.
func (a argument) form() string {
	name := a.Name
	if len(a.Choices) > 0 {
		name = strings.Join(a.Choices, "|")
	}
	switch a.Count {
	case countMay:
		return "[" + name + "]"
	case countAny:
		return "[" + name + "...]"
	case countSome:
		return name + " [" + name + "...]"
	default:
		return name
	}
}

// usage is the line that shows how the operation is written.
func (op operation) usage() string {
	form := op.form
	if form == "" {
		forms := make([]string, len(op.args))
		for i, a := range op.args {
			forms[i] = a.form()
		}
		form = strings.Join(forms, " ")
	}
	return strings.TrimSpace(op.path + " " + form)
}

// wrongUse refuses the words of the operation.
//
// [SECURITY] it shows how the operation is written and never what was given, which can be a key in the wrong place.
func (op operation) wrongUse() error { return usagef("use gotato %s", op.usage()) }

// input is what one invocation of an operation was given.
type input struct {
	// typed is the text after the flags.
	typed

	// args are the operands, by their place.
	args  []string
	flags *flag.FlagSet
	stdin io.Reader
	out   io.Writer
	// daemon is a Client of the Daemon, which is started when none runs.
	daemon func(ctx context.Context) (*client.Client, error)
}

// arg is the operand at a place, or "" when it was left out.
func (in *input) arg(place int) string {
	if place < len(in.args) {
		return in.args[place]
	}
	return ""
}

// given reports whether the person gave a flag, by either of its names. The
// value does not tell: it can be the default, or empty.
func (in *input) given(name string) bool { return given(in.flags, name) }

// ask prints what the Daemon answers.
func (in *input) ask(ctx context.Context, question func(c *client.Client) (any, error)) error {
	c, err := in.daemon(ctx)
	if err != nil {
		return err
	}
	return in.print(question(c))
}

// change has the Daemon change something that it answers nothing about.
func (in *input) change(ctx context.Context, order func(c *client.Client) error) error {
	return in.ask(ctx, func(c *client.Client) (any, error) { return map[string]bool{"ok": true}, order(c) })
}

// print writes the answer of an operation as one line of JSON, or returns err.
func (in *input) print(v any, err error) error {
	if err != nil {
		return err
	}
	enc := json.NewEncoder(in.out)
	// The address of a sign-in is copied from the line as it stands.
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// flagSet is a new set of the flags the operation takes.
func (op operation) flagSet() *flag.FlagSet {
	f := newFlagSet(op.path)
	if op.flags != nil {
		op.flags(f)
	}
	return f
}

// parse reads the words that follow the path.
func (op operation) parse(given []string) (*input, error) {
	in, err := op.read(given)
	if err != nil {
		if advice := op.outputAdvice(given); advice != nil {
			return nil, advice
		}
	}
	return in, err
}

func (op operation) read(given []string) (*input, error) {
	in := &input{flags: op.flagSet()}
	rest, err := op.readOperands(in, given)
	if err != nil {
		return nil, err
	}
	if n := len(op.args); n > 0 && op.args[n-1].Type == typeText {
		in.typed, err = readTyped(in.flags, rest)
		if err != nil {
			return nil, usagef("%w", err)
		}
		return in, nil
	}
	if op.flags == nil && len(rest) > 0 {
		return nil, op.wrongUse()
	}
	if err := in.flags.Parse(rest); err != nil {
		return nil, usagef("%w", err)
	}
	if in.flags.NArg() > 0 {
		return nil, op.wrongUse()
	}
	return in, nil
}

// readOperands gives in the operands that stand before the flags, and returns
// the words after them.
func (op operation) readOperands(in *input, given []string) (rest []string, err error) {
	rest = given
	for _, a := range op.args {
		if a.Type == typeText {
			break
		}
		taken := a.take(rest)
		if len(taken) == 0 && (a.Count == countOne || a.Count == countSome) {
			return nil, op.wrongUse()
		}
		in.args = append(in.args, taken...)
		rest = rest[len(taken):]
	}
	return rest, nil
}

// take is the words at the front of given that are of the argument.
func (a argument) take(given []string) []string {
	width, end := 1, 0
	if a.Type == typePair {
		width = 2
	}
	for len(given)-end >= width && a.takes(given[end]) {
		end += width
		if a.Count == countOne || a.Count == countMay {
			break
		}
	}
	return given[:end]
}

func (a argument) takes(word string) bool {
	if len(a.Choices) > 0 {
		return slices.Contains(a.Choices, word)
	}
	return a.free || isID(word)
}

// isID reports whether word can name something, and is not a flag in its
// place.
func isID(word string) bool { return strings.TrimSpace(word) != "" && !strings.HasPrefix(word, "-") }

// newFlagSet is an empty set of flags whose errors are returned and printed
// nowhere.
func newFlagSet(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

// given reports whether a flag of f was given, by either of its names.
func given(f *flag.FlagSet, name string) (found bool) {
	f.Visit(func(v *flag.Flag) {
		found = found || v.Name == name || v.Name == shortNames[name]
	})
	return found
}

// usagef is an ErrUsage that says what is wrong without double-wrapping ErrUsage.
func usagef(format string, args ...any) error {
	inner := fmt.Errorf(format, args...)
	if errors.Is(inner, ErrUsage) {
		return inner
	}
	return fmt.Errorf("%w: %w", ErrUsage, inner)
}

// find is the operation args begin with, and the words after its path.
func find(ops []operation, args []string) (op operation, rest []string, ok bool) {
	for _, op := range ops {
		path := strings.Fields(op.path)
		if len(args) >= len(path) && slices.Equal(args[:len(path)], path) {
			return op, args[len(path):], true
		}
	}
	return operation{}, nil, false
}

// isGroup reports whether topic names several operations and is none itself.
func isGroup(ops []operation, topic string) bool {
	return slices.ContainsFunc(ops, func(op operation) bool { return strings.HasPrefix(op.path, topic+" ") })
}
