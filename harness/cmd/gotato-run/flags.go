package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// usage is what the command says to a person who used it wrongly.
const usage = `usage: gotato-run [flags] [prompt words...]   run a prompt
       gotato-run daemon                      run the Daemon

The prompt is the words joined by spaces, or standard input when there are none.

flags:
  --model <provider/model>  the model of the Run; empty keeps your default
  --effort <effort>         the effort of the Run; empty keeps your default
  --prompts <file>          a JSON array of prompts, sent in order to one conversation
  --json                    print each Event as a line of JSON, not the final answers
  --continue                go on with the newest conversation of this directory
  --session <id>            go on with the conversation named
  --temporary               keep the conversation in this process only
  --help                    say this

exit codes: 0 every Run completed, 1 one did not, 2 a wrong use, 130 after Control+C
`

// options are what the command line asks for.
type options struct {
	model, effort string
	promptsFile   string
	json          bool
	cont          bool
	session       string
	temporary     bool
	words         []string
	// prompts is what the run sends, read once the flags are: the prompts of
	// the file, or the one prompt of the words or of standard input.
	prompts []string
}

// parseOptions reads the flags and the prompt words of args, and refuses a
// wrong use with an error that wraps errUsage.
func parseOptions(args []string) (options, error) {
	var o options
	flags := flag.NewFlagSet("gotato-run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&o.model, "model", "", "the model of the Run")
	flags.StringVar(&o.effort, "effort", "", "the effort of the Run")
	flags.StringVar(&o.promptsFile, "prompts", "", "a file of prompts")
	flags.BoolVar(&o.json, "json", false, "print Events as JSON")
	flags.BoolVar(&o.cont, "continue", false, "go on with the newest conversation of this directory")
	flags.StringVar(&o.session, "session", "", "go on with this conversation")
	flags.BoolVar(&o.temporary, "temporary", false, "keep nothing")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return o, errHelp
	case err != nil:
		return o, fmt.Errorf("%w: %w", errUsage, err)
	}
	o.words = flags.Args()
	return o, o.check()
}

// check refuses a combination of options that makes no sense.
func (o options) check() error {
	switch {
	case o.cont && o.session != "":
		return fmt.Errorf("%w: --continue and --session name a conversation each", errUsage)
	case o.temporary && (o.cont || o.session != ""):
		return fmt.Errorf("%w: --temporary keeps no conversation to go on with", errUsage)
	case o.promptsFile != "" && strings.TrimSpace(strings.Join(o.words, " ")) != "":
		return fmt.Errorf("%w: give the prompts either as words or in --prompts, not both", errUsage)
	}
	return nil
}

// promptsOf is the prompts of a run: those of the --prompts file, or the
// words of the command line as one prompt, or else all of stdin.
func promptsOf(o options, stdin io.Reader) ([]string, error) {
	if o.promptsFile != "" {
		return promptsInFile(o.promptsFile)
	}
	prompt := strings.TrimSpace(strings.Join(o.words, " "))
	if prompt == "" {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read the prompt from standard input: %w", err)
		}
		prompt = strings.TrimSpace(string(raw))
	}
	if prompt == "" {
		return nil, fmt.Errorf("%w: no prompt given", errUsage)
	}
	return []string{prompt}, nil
}

// promptsInFile reads a JSON array of prompts from the file at path.
func promptsInFile(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the prompts: %w", err)
	}
	var prompts []string
	if err := json.Unmarshal(raw, &prompts); err != nil {
		return nil, fmt.Errorf("read the prompts of %s: %w", path, err)
	}
	if len(prompts) == 0 || slices.ContainsFunc(prompts, func(p string) bool { return strings.TrimSpace(p) == "" }) {
		return nil, fmt.Errorf("%s holds no prompts, or an empty one", path)
	}
	return prompts, nil
}
