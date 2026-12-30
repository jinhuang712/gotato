package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

const (
	// defaultTimeout is how long a command runs when the call names no timeout.
	defaultTimeout = 120 * time.Second
	// maxTimeout is the longest a command may run.
	maxTimeout = 3600 * time.Second
	// changedListMax is the most changed files a result lists; the rest are
	// counted, so a command that installs a package does not fill the Record.
	changedListMax = 100
)

// bashTool is the bash tool.
type bashTool struct{ s *Sandbox }

// Spec describes bash.
func (bashTool) Spec() models.ToolSpec { return bashSpec }

// Execute runs one command in the workspace, or starts it as a background
// task.
func (t bashTool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.BashArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return tool.Failed(failure, nil), nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return tool.Failed("The command is empty. Give a shell command to run.", nil), nil
	}
	req := ExecRequest{Session: use.SessionID, Workspace: ws, Command: args.Command, Timeout: timeoutOf(args.Timeout)}
	if args.Background {
		return t.s.startBackground(req), nil
	}
	return t.s.runCommand(ctx, req, progress)
}

// timeoutOf is the timeout a call asks for, within the bounds.
func timeoutOf(seconds int) time.Duration {
	if seconds <= 0 {
		return defaultTimeout
	}
	return time.Duration(min(seconds, int(maxTimeout/time.Second))) * time.Second
}

// runCommand runs one command until it exits, its timeout passes or ctx ends.
// When ctx ends it returns within lastWords, with what the command printed and
// ctx's error.
func (s *Sandbox) runCommand(ctx context.Context, req ExecRequest, progress models.ToolProgressFunc) (models.ToolResult, error) {
	var err error
	if req.Scratchpad, err = s.commandScratchpad(req.Session); err != nil {
		return tool.Failed(fmt.Sprintf("Cannot run the command: %v.", err), nil), nil
	}
	out := newOutput(s.keeperOf(ctx, req.Session, req.Scratchpad), progress)
	defer out.discard()
	stopProgress := out.progress.start()
	res, err := s.backend.Run(ctx, req, out)
	stopProgress()
	if err != nil && ctx.Err() != nil {
		return printedSoFar(out), ctx.Err()
	}
	meta := changedFilesMeta(res)
	switch {
	case res.TimedOut:
		return tool.Failed(fmt.Sprintf("Timed out after %d s.\n%s", int(req.Timeout/time.Second), withOutside(out.settle(), res)), meta), nil
	case err != nil:
		return tool.Failed(fmt.Sprintf("Cannot run the command: %v.", err), meta), nil
	}
	meta[contract.MetaExitCode] = strconv.Itoa(res.ExitCode)
	text := withExitCode(out.settle(), res.ExitCode)
	if res.Left != nil {
		maps.Copy(meta, res.Left.meta())
		text = withLine(text, "[Still running as "+res.Left.text()+"]")
	}
	return tool.OK(withOutside(text, res), meta), nil
}

// commandScratchpad returns the Scratchpad a command of session gets, which it
// creates, or "" when the Executor manages its own.
func (s *Sandbox) commandScratchpad(session models.SessionID) (string, error) {
	if s.cfg.ScratchDir == "" {
		return "", nil
	}
	return s.MakeScratchpad(session)
}

// printedSoFar is the result of a canceled command: its output, or no content
// when it printed nothing.
func printedSoFar(out *output) models.ToolResult {
	text := out.settle()
	if text == "" {
		return models.ToolResult{}
	}
	return tool.Failed(text, nil)
}

// withExitCode is the output of a command that exited, with its code when it is
// not 0.
func withExitCode(text string, code int) string {
	if code == 0 {
		return text
	}
	return withLine(text, fmt.Sprintf("[exit code %d]", code))
}

// withOutside is text with a word on the process that goes on outside the
// command, if one does.
func withOutside(text string, res ExecResult) string {
	if !res.Outside {
		return text
	}
	return withLine(text, "[A process outside this command goes on, and nobody watches it.]")
}

// withLine is text with line after it, on a line of its own.
func withLine(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + line
}

// changedFilesMeta is the metadata of the files a command changed: the first
// changedListMax of them, and the count of the rest.
func changedFilesMeta(res ExecResult) map[string]string {
	meta := map[string]string{}
	listed := res.Changed[:min(len(res.Changed), changedListMax)]
	if len(listed) > 0 {
		data, _ := json.Marshal(listed)
		meta[contract.MetaChanged] = string(data)
	}
	if more := res.ChangedMore + len(res.Changed) - len(listed); more > 0 {
		meta[contract.MetaChangedMore] = strconv.Itoa(more)
	}
	return meta
}
