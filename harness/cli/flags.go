package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const runUsage = "gotato [flags] [PROMPT...]"

type options struct {
	placeFlags
	typed

	model, effort           string
	promptsFile, promptFile string
	format                  format
	jsonStream              bool
	output                  string
	cont, temporary         bool
	fork, dryRun, desktop   bool
	noSubagents, unbound    bool
	session, workspace      string
	timeout                 time.Duration
	files, prompts          []string
	attachments             []contract.Attachment
}

func (o *options) flags() *flag.FlagSet {
	f := newFlagSet("gotato")
	o.format = formatText
	f.StringVar(&o.dir, "cd", "", "Use DIR as the workspace and base for relative paths")
	f.StringVar(&o.model, "model", "", "Choose provider/model")
	f.StringVar(&o.effort, "effort", "", "Set the reasoning effort for this run")
	f.StringVar(&o.promptFile, "prompt-file", "", "Read one text prompt from FILE or - for stdin")
	f.StringVar(&o.promptsFile, "prompts", "", "Read a JSON array of prompts from FILE or - for stdin")
	f.Var(repeated{values: &o.files}, "file", "Attach a file, image or folder to the first prompt (repeatable)")
	f.BoolVar(&o.cont, "continue", false, "Continue the newest top-level session in the selected directory")
	f.StringVar(&o.session, "resume", "", "Resume a Desktop or CLI session by ID in its original workspace")
	f.BoolVar(&o.desktop, "desktop", false, "Show this same session in Desktop while the terminal follows it")
	f.BoolVar(&o.fork, "fork", false, "Fork --resume or --continue before sending. With --resume, -C sets the fork workspace")
	f.Uint64Var(&o.at, "at", 0, "Fork at entry number SEQ, inclusive (needs --fork)")
	f.StringVar(&o.before, "before", "", "Fork before user message MSG (needs --fork)")
	f.StringVar(&o.title, "title", "", "Name the new session or fork")
	f.BoolVar(&o.temporary, "temporary", false, "Keep the session in this process only")
	f.BoolVar(&o.unbound, "unbound", false, "Start a new or forked session with no bound folder or Workspace")
	f.BoolVar(&o.noSubagents, "no-subagents", false, "Disable subagent tools (spawn, send, peek and control) for a new or forked session")
	f.DurationVar(&o.timeout, "timeout", 0, "Stop this invocation after a duration such as 30s or 5m")
	f.Var(choice[format]{&o.format, outputFormats}, "format", "Output text, json (one result) or jsonl (event stream)")
	f.BoolVar(&o.jsonStream, "json", false, "Stream one JSON object per event, equivalent to --format jsonl")
	f.StringVar(&o.output, "output-last-message", "", "Write the last successful answer to FILE")
	f.BoolVar(&o.dryRun, "dry-run", false, "Validate inputs and print a JSON plan without starting the Daemon or a model")
	addShortNames(f)
	return f
}

// format is the form in which the answers of a Run are printed.
type format string

const (
	// formatText is each answer as it stands, and the default.
	formatText format = "text"
	// formatJSON is one receipt, once the last Run has ended.
	formatJSON format = "json"
	// formatJSONL is each Event on its own line, as it comes.
	formatJSONL format = "jsonl"
)

var outputFormats = []format{formatText, formatJSON, formatJSONL}

// shortNames are the flags with a second name, of one letter.
var shortNames = map[string]string{
	"cd": "C", "model": "m", "file": "f", "resume": "r", "continue": "c", "output-last-message": "o",
}

// addShortNames gives the flags that f has their second name.
func addShortNames(f *flag.FlagSet) {
	for long, short := range shortNames {
		if v := f.Lookup(long); v != nil {
			f.Var(v.Value, short, long)
		}
	}
}

func parseOptions(args []string) (options, error) {
	var o options
	f := o.flags()
	var err error
	o.typed, err = readTyped(f, args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return o, errHelp
	case err != nil:
		return o, usagef("%w", err)
	}
	o.note(f)
	// [CONTRACT] An empty or missing ID must never turn a resume into a new Session.
	if given(f, "resume") && !isID(o.session) {
		return o, usagef("--resume requires a session ID")
	}
	if o.jsonStream {
		if o.format == formatJSON {
			return o, usagef("choose --json for events or --format json for one result")
		}
		o.format = formatJSONL
	}
	if err := o.check(); err != nil {
		return o, err
	}
	if err := o.resolvePaths(); err != nil {
		return o, usagef("%w", err)
	}
	return o, nil
}

// resumes says the Run starts from an existing session.
func (o *options) resumes() bool { return o.cont || o.session != "" }

// goesOn says the Run is of an existing session itself, and not of a copy.
func (o *options) goesOn() bool { return o.resumes() && !o.fork }

func (o *options) check() error {
	for _, check := range []func() error{o.checkTarget, o.checkScope, o.placeFlags.check, o.checkPlace, o.checkIO} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (o *options) checkTarget() error {
	switch {
	case o.desktop && o.temporary:
		return usagef("--desktop requires a persistent session")
	case o.cont && o.session != "":
		return usagef("choose --continue or --resume")
	case o.temporary && o.resumes():
		return usagef("--temporary keeps no conversation to resume")
	case o.fork && !o.resumes():
		return usagef("--fork needs --continue or --resume")
	}
	return nil
}

func (o *options) checkScope() error {
	switch {
	case o.session != "" && o.dirSet && !o.fork:
		return usagef("a named session already has a workspace, omit --cd or add --fork")
	case o.unbound && o.dirSet:
		return usagef("choose --unbound or --cd, not both")
	case o.unbound && o.goesOn():
		return usagef("--unbound applies only to a new or forked session")
	case o.noSubagents && o.goesOn():
		return usagef("--no-subagents applies only to a new or forked session")
	}
	return nil
}

// checkPlace refuses the point of a copy where nothing is copied, and a new
// title for a session that has one.
func (o *options) checkPlace() error {
	if (o.beforeSet || o.atSet) && !o.fork {
		return usagef("--before and --at require --fork")
	}
	if o.titleSet && o.goesOn() {
		return usagef("use session rename to change an existing title")
	}
	return nil
}

func (o *options) checkIO() error {
	if (o.promptFile != "" || o.promptsFile != "") && len(o.words) > 0 {
		return usagef("choose a file or prompt words")
	}
	if o.promptFile != "" && o.promptsFile != "" {
		return usagef("choose --prompt-file or --prompts")
	}
	if o.timeout < 0 {
		return usagef("negative timeout")
	}
	return nil
}

func (o *options) resolvePaths() error {
	dir, err := directory(o.dir)
	if err != nil {
		return err
	}
	o.dir = dir
	if !o.unbound {
		o.workspace = dir
	}
	for _, path := range []*string{&o.output, &o.promptFile, &o.promptsFile} {
		if *path != "" && *path != "-" && !filepath.IsAbs(*path) {
			*path = filepath.Join(dir, *path)
		}
	}
	if o.output == "-" {
		return errors.New("choose a file for --output-last-message")
	}
	if o.output != "" {
		if err := checkOutputPath(o.output); err != nil {
			return err
		}
	}
	return o.resolveAttachments(dir)
}

func (o *options) resolveAttachments(dir string) error {
	for _, name := range o.files {
		a, err := attachment(dir, name, len(o.attachments)+1)
		if err != nil {
			return err
		}
		o.attachments = append(o.attachments, a)
	}
	return nil
}

// checkOutputPath verifies upfront that --output-last-message points into an
// existing directory and is not a directory itself, before starting a Run.
func checkOutputPath(path string) error {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return fmt.Errorf("--output-last-message is a directory: %s", path)
	}
	parent := filepath.Dir(path)
	info, err := os.Stat(parent)
	if err != nil {
		return fmt.Errorf("--output-last-message directory does not exist: %s", parent)
	}
	if !info.IsDir() {
		return fmt.Errorf("--output-last-message parent is not a directory: %s", parent)
	}
	return nil
}
