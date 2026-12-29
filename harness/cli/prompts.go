package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

const pipedStdinNoticeDelay = 2 * time.Second

// typed is the text that the person wrote after the flags.
type typed struct {
	words []string
	// literal says it came after "--", so a "-" is a "-".
	literal bool
}

// readTyped parses the flags of f in args and returns the text after them. It
// separates literal text after -- before flag.Parse can consume the separator
// as a missing flag value.
func readTyped(f *flag.FlagSet, args []string) (typed, error) {
	end := slices.Index(args, "--")
	flags := args
	if end >= 0 {
		flags = args[:end]
	}
	if err := f.Parse(flags); err != nil {
		return typed{}, err
	}
	if end >= 0 && f.NArg() == 0 {
		return typed{words: args[end+1:], literal: true}, nil
	}
	// [CONTRACT] A misplaced operation flag must not silently send work to the wrong session.
	for _, word := range f.Args() {
		if !strings.HasPrefix(word, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(word, "-"), "=")
		if strings.HasPrefix(word, "--") || word == "-h" || f.Lookup(name) != nil {
			return typed{}, errors.New("put flags before text, or use -- before literal text")
		}
	}
	if end >= 0 {
		return typed{}, errors.New("put -- before the first prompt word")
	}
	return typed{words: f.Args()}, nil
}

// promptsOf reads prompt words, one plain file or an ordered JSON batch.
func promptsOf(o *options, stdin io.Reader) ([]string, error) {
	return promptsOfContext(context.Background(), o, stdin, nil)
}

// promptsOfContext reads prompt words, one plain file or an ordered JSON batch
// while respecting context cancellation and timeouts on stdin reads. The first
// prompt ends with the marks of the files attached to it.
func promptsOfContext(ctx context.Context, o *options, stdin io.Reader, warn func(string)) (prompts []string, err error) {
	switch {
	case o.promptsFile != "":
		prompts, err = promptBatch(ctx, o.promptsFile, stdin)
	case o.promptFile != "":
		prompts = make([]string, 1)
		prompts[0], err = promptIn(ctx, o.promptFile, stdin)
	default:
		prompts = make([]string, 1)
		prompts[0], err = o.promptCombined(ctx, stdin, warn)
	}
	if err != nil || len(o.attachments) == 0 {
		return prompts, err
	}
	marks := make([]string, len(o.attachments))
	for i, file := range o.attachments {
		marks[i] = file.Mark()
	}
	prompts[0] += "\n" + strings.Join(marks, " ")
	return prompts, nil
}

// prompt returns the prompt text, reading stdin when no words or bare "-" are
// given, or combining non-TTY piped stdin with prompt words.
func (t typed) prompt(stdin io.Reader) (string, error) {
	return t.promptCombined(context.Background(), stdin, nil)
}

// promptExplicit returns the prompt words or reads stdin only when omitted or
// bare "-", so operational subcommands like `session message` never block on an
// inherited open pipe when message text is already given.
func (t typed) promptExplicit(ctx context.Context, stdin io.Reader) (string, error) {
	prompt := strings.TrimSpace(strings.Join(t.words, " "))
	if t.literal {
		return prompt, checkPrompt(prompt)
	}
	if len(t.words) == 0 || prompt == "-" {
		return promptIn(ctx, "-", stdin)
	}
	return prompt, checkPrompt(prompt)
}

// promptCombined returns the text, standard input when there is no word or bare
// "-", or both joined when words are given alongside piped standard input.
func (t typed) promptCombined(ctx context.Context, stdin io.Reader, warn func(string)) (string, error) {
	prompt := strings.TrimSpace(strings.Join(t.words, " "))
	if t.literal {
		return prompt, checkPrompt(prompt)
	}
	if len(t.words) == 0 || prompt == "-" {
		return promptIn(ctx, "-", stdin)
	}
	if err := checkPrompt(prompt); err != nil {
		return "", err
	}
	piped, err := readPipedPrompt(ctx, stdin, warn)
	if err != nil {
		return "", err
	}
	if piped != "" {
		prompt = prompt + "\n\n" + piped
	}
	return prompt, nil
}

func readPipedPrompt(ctx context.Context, stdin io.Reader, warn func(string)) (string, error) {
	if stdin == nil {
		return "", nil
	}
	if f, ok := stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return "", nil
		}
	}
	raw, err := readStdinContext(ctx, stdin, warn, pipedStdinNoticeDelay)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func checkPrompt(prompt string) error {
	if prompt == "" {
		return usagef("no prompt given")
	}
	return nil
}

// promptIn is the one prompt that a file holds.
func promptIn(ctx context.Context, path string, stdin io.Reader) (string, error) {
	raw, err := promptBytes(ctx, path, stdin)
	if err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(string(raw))
	return prompt, checkPrompt(prompt)
}

func promptBatch(ctx context.Context, path string, stdin io.Reader) ([]string, error) {
	data, err := promptBytes(ctx, path, stdin)
	if err != nil {
		return nil, err
	}
	var prompts []string
	if err := json.Unmarshal(data, &prompts); err != nil {
		return nil, usagef("read prompts: %w", err)
	}
	if len(prompts) == 0 || slices.ContainsFunc(prompts, func(p string) bool { return strings.TrimSpace(p) == "" }) {
		return nil, usagef("expected a nonempty list of nonempty prompts")
	}
	return prompts, nil
}

// promptBytes reads the file at path, or standard input when path is "-".
func promptBytes(ctx context.Context, path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		return readStdinContext(ctx, stdin, nil, 0)
	}
	return os.ReadFile(path)
}

func readStdinContext(ctx context.Context, stdin io.Reader, warn func(string), noticeDelay time.Duration) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type readResult struct {
		data []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		data, err := io.ReadAll(stdin)
		done <- readResult{data: data, err: err}
	}()
	var noticeC <-chan time.Time
	var timer *time.Timer
	if noticeDelay > 0 && warn != nil {
		timer = time.NewTimer(noticeDelay)
		defer timer.Stop()
		noticeC = timer.C
	}
	for {
		select {
		case res := <-done:
			if res.err != nil {
				return nil, fmt.Errorf("read the prompt from standard input: %w", res.err)
			}
			return res.data, nil
		case <-noticeC:
			warn("waiting for piped standard input (press Ctrl+C to cancel, or use -- before the prompt to skip stdin)")
			noticeC = nil
		case <-ctx.Done():
			// [LIVENESS] Abort a stalled stdin read promptly on Ctrl+C or --timeout.
			return nil, ctx.Err()
		}
	}
}
