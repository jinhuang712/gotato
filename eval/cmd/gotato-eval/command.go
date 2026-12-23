package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// action is what a command does once its line is read.
type action func(ctx context.Context, operands []string, out io.Writer) error

// command is one of the things gotato-eval does.
type command struct {
	name string
	// needs is how its usage writes the flags a call cannot do without or most
	// calls have, and operands the words it takes, all of them needed.
	needs    string
	operands []string
	// about says in a line what the command does.
	about string
	// bind declares the command's flags on a FlagSet and returns what it does
	// once they are read.
	bind func(*flag.FlagSet) action
	// raw runs a command that reads its own line; bind is then absent.
	raw func(ctx context.Context, args []string, out io.Writer) error
}

// commands are the subcommands, in the order the usage lists them.
var commands = []command{
	{
		name: "run", needs: "(--suite S | --task ID) --model P/M --max-cost USD", bind: bindRun,
		about: "plays tasks with an agent and keeps each trial in the run's folder",
	},
	{
		name: "report", operands: []string{"<run>"}, bind: bindReport,
		about: "prints a run, a folder or a kept file, as a table per task",
	},
	{
		name: "diff", operands: []string{"<A>", "<B>"}, bind: bindDiff,
		about: "compares two runs task by task, and fails when a task that passed in A passes no trial in B",
	},
	{
		name: "keep", operands: []string{"<run>", "<name>"}, bind: bindKeep,
		about: "writes a run's trials, stripped, to eval/baselines/<name>.jsonl",
	},
	{
		name: "changed", needs: "(-n | --max-cost USD)", bind: bindChanged,
		about: "plays the tasks a branch moves on its base and on its change, and compares the two",
	},
	{
		name: "list", bind: bindList,
		about: "prints the tasks",
	},
	{
		name: "cli", needs: "--gotato PATH --case history|keymap|recover|receipt|steer",
		about: "lets an operator on stdin try the gotato command, with no model",
		raw: func(ctx context.Context, args []string, out io.Writer) error {
			return cliCommand(ctx, args, os.Stdin, out)
		},
	},
}

// line is how the command is called.
func (c command) line() string {
	words := []string{"gotato-eval", c.name}
	if c.needs != "" {
		words = append(words, c.needs)
	}
	if c.bind != nil {
		words = append(words, "[flags]")
	}
	return strings.Join(append(words, c.operands...), " ")
}

// run reads args, with the command's flags before, between or after its
// operands, and does what they ask, or prints its help for -h.
func (c command) run(ctx context.Context, args []string, out io.Writer) error {
	if c.raw != nil {
		return c.raw(ctx, args, out)
	}
	fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	do := c.bind(fs)
	operands, err := parseArgs(fs, args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		c.help(fs, out)
		return nil
	case err != nil:
		return fmt.Errorf("%s: %w; gotato-eval %s -h lists its flags", c.name, err, c.name)
	case len(operands) != len(c.operands):
		return fmt.Errorf("%s takes %s: %s", c.name, c.count(), c.line())
	}
	if err := do(ctx, operands, out); err != nil {
		return fmt.Errorf("%s: %w", c.name, err)
	}
	return nil
}

// count says how many operands the command takes.
func (c command) count() string {
	switch n := len(c.operands); n {
	case 0:
		return "no operand"
	case 1:
		return "1 operand"
	default:
		return fmt.Sprintf("%d operands", n)
	}
}

// help prints what the command does and its flags.
func (c command) help(fs *flag.FlagSet, out io.Writer) {
	fmt.Fprintf(out, "usage: %s\n%s %s\n", c.line(), c.name, c.about)
	fs.SetOutput(out)
	fs.PrintDefaults()
}

// parseArgs parses fs over args, with its flags before, between or after the
// operands, and returns the operands.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var operands []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return operands, nil
		}
		operands = append(operands, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// errUsage is a call that names no command there is.
var errUsage = errors.New("name one of the commands")

// usage is every command, with how it is called.
func usage() string {
	var b strings.Builder
	for _, c := range commands {
		fmt.Fprintf(&b, "  %s\n      %s\n", c.line(), c.about)
	}
	return b.String() + "gotato-eval <command> -h lists the flags of a command"
}

// dispatch runs the command that args name.
func dispatch(ctx context.Context, args []string, out io.Writer) error {
	for _, c := range commands {
		if len(args) > 0 && c.name == args[0] {
			return c.run(ctx, args[1:], out)
		}
	}
	return fmt.Errorf("%w:\n%s", errUsage, usage())
}
