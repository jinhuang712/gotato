package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const runUsage = "usage: gotato [flags] [PROMPT...]"

type options struct {
	model, effort                      string
	promptsFile, promptFile            string
	format, output                     string
	json, cont, temporary              bool
	fork, dryRun, desktop, literal     bool
	noSubagents, unbound               bool
	dirSet, atSet, beforeSet, titleSet bool
	session, title, dir, before        string
	workspace                          string
	at                                 uint64
	timeout                            time.Duration
	files, words, prompts              []string
	attachments                        []contract.Attachment
}

func (o *options) flags() *flag.FlagSet {
	f := flag.NewFlagSet("gotato", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.dir, "cd", "", "Use DIR as the workspace and base for relative paths")
	f.StringVar(&o.model, "model", "", "Choose provider/model")
	f.StringVar(&o.effort, "effort", "", "Set the reasoning effort for this run")
	f.StringVar(&o.promptFile, "prompt-file", "", "Read one text prompt from FILE or - for stdin")
	f.StringVar(&o.promptsFile, "prompts", "", "Read a JSON array of prompts from FILE or - for stdin")
	f.Func("file", "Attach a file, image or folder to the first prompt (repeatable)", func(path string) error {
		o.files = append(o.files, path)
		return nil
	})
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
	f.StringVar(&o.format, "format", "text", "Output text, json (one result) or jsonl (event stream)")
	f.BoolVar(&o.json, "json", false, "Stream one JSON object per event, equivalent to --format jsonl")
	f.StringVar(&o.output, "output-last-message", "", "Write the last successful answer to FILE")
	f.BoolVar(&o.dryRun, "dry-run", false, "Validate inputs and print a JSON plan without starting the Daemon or a model")
	for long, short := range runAliases {
		f.Var(f.Lookup(long).Value, short, long)
	}
	return f
}

var outputFormats = []string{"text", "json", "jsonl"}

var runAliases = map[string]string{
	"cd": "C", "model": "m", "file": "f", "resume": "r", "continue": "c", "output-last-message": "o",
}

// parseTextFlags separates literal text after -- before flag.Parse can
// consume the separator as a missing flag value.
func parseTextFlags(f *flag.FlagSet, args []string) (words []string, literal bool, err error) {
	end := slices.Index(args, "--")
	flags := args
	if end >= 0 {
		flags = args[:end]
	}
	if err := f.Parse(flags); err != nil {
		return nil, false, err
	}
	if end >= 0 && f.NArg() == 0 {
		return args[end+1:], true, nil
	}
	// [CONTRACT] A misplaced operation flag must not silently send work to the wrong session.
	for _, word := range f.Args() {
		if !strings.HasPrefix(word, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(word, "-"), "=")
		if strings.HasPrefix(word, "--") || word == "-h" || f.Lookup(name) != nil {
			return nil, false, errors.New("put flags before text, or use -- before literal text")
		}
	}
	if end >= 0 {
		return nil, false, errors.New("put -- before the first prompt word")
	}
	return f.Args(), false, nil
}

func parseOptions(args []string) (options, error) {
	var o options
	f := o.flags()
	var err error
	o.words, o.literal, err = parseTextFlags(f, args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return o, errHelp
	case err != nil:
		return o, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	// [CONTRACT] An empty or missing ID must never turn a resume into a new Session.
	var invalidID bool
	f.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "resume", runAliases["resume"]:
			invalidID = strings.TrimSpace(o.session) == "" || strings.HasPrefix(o.session, "-")
		case "cd", runAliases["cd"]:
			o.dirSet = true
		case "at":
			o.atSet = true
		case "before":
			o.beforeSet = true
		case "title":
			o.titleSet = true
		}
	})
	if invalidID {
		return o, fmt.Errorf("%w: --resume requires a session ID", ErrUsage)
	}
	if err := o.check(); err != nil {
		return o, err
	}
	if err := o.resolvePaths(); err != nil {
		return o, fmt.Errorf("%w: %w", ErrUsage, err)
	}
	return o, nil
}

func (o options) check() error {
	if err := o.checkTarget(); err != nil {
		return err
	}
	if err := o.checkScope(); err != nil {
		return err
	}
	if err := o.checkCutPoint(); err != nil {
		return err
	}
	if err := o.checkTitle(); err != nil {
		return err
	}
	return o.checkIO()
}

func (o options) checkTarget() error {
	switch {
	case o.desktop && o.temporary:
		return fmt.Errorf("%w: --desktop requires a persistent session", ErrUsage)
	case o.cont && o.session != "":
		return fmt.Errorf("%w: choose --continue or --resume", ErrUsage)
	case o.temporary && (o.cont || o.session != ""):
		return fmt.Errorf("%w: --temporary keeps no conversation to resume", ErrUsage)
	case o.fork && !o.cont && o.session == "":
		return fmt.Errorf("%w: --fork needs --continue or --resume", ErrUsage)
	}
	return nil
}

func (o options) checkScope() error {
	switch {
	case o.session != "" && o.dirSet && !o.fork:
		return fmt.Errorf("%w: a named session already has a workspace, omit --cd or add --fork", ErrUsage)
	case o.unbound && o.dirSet:
		return fmt.Errorf("%w: choose --unbound or --cd, not both", ErrUsage)
	case o.unbound && !o.fork && (o.cont || o.session != ""):
		return fmt.Errorf("%w: --unbound applies only to a new or forked session", ErrUsage)
	case o.noSubagents && !o.fork && (o.cont || o.session != ""):
		return fmt.Errorf("%w: --no-subagents applies only to a new or forked session", ErrUsage)
	}
	return nil
}

func (o options) checkCutPoint() error {
	switch {
	case o.dirSet && strings.TrimSpace(o.dir) == "":
		return fmt.Errorf("%w: --cd requires a directory", ErrUsage)
	case o.atSet && o.at == 0:
		return fmt.Errorf("%w: --at must be positive", ErrUsage)
	case o.beforeSet && strings.TrimSpace(o.before) == "":
		return fmt.Errorf("%w: --before requires a message ID", ErrUsage)
	case o.before != "" && o.at != 0:
		return fmt.Errorf("%w: choose --before or --at, not both", ErrUsage)
	case (o.beforeSet || o.atSet) && !o.fork:
		return fmt.Errorf("%w: --before and --at require --fork", ErrUsage)
	}
	return nil
}

func (o options) checkTitle() error {
	if !o.titleSet {
		return nil
	}
	if strings.TrimSpace(o.title) == "" {
		return fmt.Errorf("%w: --title must not be blank", ErrUsage)
	}
	if !o.fork && (o.cont || o.session != "") {
		return fmt.Errorf("%w: use session rename to change an existing title", ErrUsage)
	}
	return nil
}

func (o options) checkIO() error {
	if (o.promptFile != "" || o.promptsFile != "") && len(o.words) > 0 {
		return fmt.Errorf("%w: choose a file or prompt words", ErrUsage)
	}
	if o.promptFile != "" && o.promptsFile != "" {
		return fmt.Errorf("%w: choose --prompt-file or --prompts", ErrUsage)
	}
	if !slices.Contains(outputFormats, o.format) {
		return fmt.Errorf("%w: --format must be text, json or jsonl", ErrUsage)
	}
	if o.json && o.format == "json" {
		return fmt.Errorf("%w: choose --json for events or --format json for one result", ErrUsage)
	}
	if o.timeout < 0 {
		return fmt.Errorf("%w: negative timeout", ErrUsage)
	}
	return nil
}

// promptsOf reads prompt words, one plain file or an ordered JSON batch.
func promptsOf(o options, stdin io.Reader) ([]string, error) {
	if o.promptsFile != "" {
		return promptBatch(o.promptsFile, stdin)
	}
	prompt := strings.TrimSpace(strings.Join(o.words, " "))
	if len(o.words) == 0 || !o.literal && prompt == "-" {
		raw, err := promptBytes(o.promptFile, stdin)
		if err != nil {
			return nil, err
		}
		prompt = strings.TrimSpace(string(raw))
	}
	if prompt == "" {
		return nil, fmt.Errorf("%w: no prompt given", ErrUsage)
	}
	return []string{prompt}, nil
}

func promptBatch(path string, stdin io.Reader) ([]string, error) {
	data, err := promptBytes(path, stdin)
	if err != nil {
		return nil, err
	}
	var prompts []string
	if err := json.Unmarshal(data, &prompts); err != nil {
		return nil, fmt.Errorf("%w: read prompts: %w", ErrUsage, err)
	}
	if len(prompts) == 0 || slices.ContainsFunc(prompts, func(p string) bool { return strings.TrimSpace(p) == "" }) {
		return nil, fmt.Errorf("%w: expected a nonempty list of nonempty prompts", ErrUsage)
	}
	return prompts, nil
}

func promptBytes(path string, stdin io.Reader) ([]byte, error) {
	if path == "" || path == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read the prompt from standard input: %w", err)
		}
		return data, nil
	}
	return os.ReadFile(path)
}

func directory(name string) (string, error) {
	dir, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return filepath.EvalSymlinks(dir)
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
	for _, name := range o.files {
		a, err := attachment(dir, name, len(o.attachments)+1)
		if err != nil {
			return err
		}
		o.attachments = append(o.attachments, a)
	}
	return nil
}

func attachment(dir, name string, number int) (contract.Attachment, error) {
	if name == "" {
		return contract.Attachment{}, errors.New("empty attachment path")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	info, err := os.Stat(name)
	if err != nil {
		return contract.Attachment{}, err
	}
	kind := contract.AttachedFile
	switch {
	case info.IsDir():
		kind = contract.AttachedFolder
	case !info.Mode().IsRegular():
		return contract.Attachment{}, fmt.Errorf("expected file or folder: %s", name)
	case slices.Contains(imageEndings, strings.ToLower(filepath.Ext(name))):
		kind = contract.AttachedImage
	}
	a := contract.Attachment{Path: name, Label: fmt.Sprintf("%s #%d", kind, number)}
	if !a.Valid() {
		return contract.Attachment{}, errors.New("invalid attachment path")
	}
	return a, nil
}

var imageEndings = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".tiff", ".tif", ".bmp"}
