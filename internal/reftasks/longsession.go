package reftasks

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The long_session task (the Runtime's goals O4 and M1): one Session played for
// 2,000 Turns, each with a 20 KB Tool Result, against a fake Model with a
// 128K-token window.
const (
	// longSessionName is the task's name in reports.
	longSessionName = "long_session"
	// LongSessionTurns is how many Turns the task plays.
	LongSessionTurns = 2000
	// LongSessionTurnsPerRun is how many Turns one Run takes: a Tool call at
	// each of them but the last, which answers.
	LongSessionTurnsPerRun = 20
	// longSessionResultBytes is the size of each Tool Result.
	longSessionResultBytes = 20 << 10
	// LongSessionWindow is the fake Model's window, in tokens.
	LongSessionWindow = 128_000
	// logsReadID is the Tool the task offers.
	logsReadID = "logs.read"
)

// LongSessionTask is the long_session task at its full size: 2,000 Turns of
// 20 KB Tool Results in 100 Runs on one Session, against a Model whose window
// is 128K tokens.
func LongSessionTask() Task {
	return LongSession(LongSessionConfig{
		Turns:       LongSessionTurns,
		PerRun:      LongSessionTurnsPerRun,
		ResultBytes: longSessionResultBytes,
		Window:      LongSessionWindow,
	})
}

// LongSessionRecapTask is LongSessionTask with the model's Recap turned on
// (M3): the task long_session_recap.
func LongSessionRecapTask() Task {
	return LongSession(LongSessionConfig{
		Turns:       LongSessionTurns,
		PerRun:      LongSessionTurnsPerRun,
		ResultBytes: longSessionResultBytes,
		Window:      LongSessionWindow,
		Recap:       true,
	})
}

// LongSessionConfig is the size of a long_session task.
type LongSessionConfig struct {
	// Turns is how many Turns the task plays.
	Turns int
	// PerRun is how many Turns one Run takes.
	PerRun int
	// ResultBytes is the size of each Tool Result.
	ResultBytes int
	// Window is the fake Model's window, in tokens.
	Window int
	// Recap turns the model's Recap on (M3), and the fake Model writes one when
	// asked.
	Recap bool
}

// LongSession is the long_session task at the size given: cfg.Turns Turns in
// Runs of cfg.PerRun Turns each, every Tool Result cfg.ResultBytes long,
// against a fake Model whose window is cfg.Window tokens. With cfg.Recap, the
// Agent turns the model's Recap on (M3), and the fake Model writes one when
// asked.
//
// The Model plays from the request alone: it calls logs.read at every Turn of
// a Run but the last, which answers, and it reads where it is in the Run from
// the ID of the last Tool call, which a compaction always keeps. It reports the
// size of each request as its input tokens (bytes ÷ 4, see RequestTokens), as a
// provider does, so a Session sees the usage it would see.
func LongSession(cfg LongSessionConfig) Task {
	runs := max(cfg.Turns/cfg.PerRun, 1)
	name := longSessionName
	if cfg.Recap {
		name += "_recap"
	}
	prompts, wants := make([]string, runs), make([]string, runs)
	for i := range runs {
		wants[i] = fmt.Sprintf("Run %d done", i+1)
		prompts[i] = fmt.Sprintf("Run %d: read the next %d logs of batch B-%04d, one after the other, and tell me when you are done.", i+1, cfg.PerRun-1, i+1)
	}
	return Task{
		Name:        name,
		Instruction: "You read the logs of a batch, one part at a time, and say when you are done.",
		Prompts:     prompts,
		Tools:       []models.Tool{logsRead(cfg.ResultBytes)},
		Model:       playing(longSessionModel{parts: cfg.PerRun - 1}.play),
		Window:      cfg.Window,
		Recap:       cfg.Recap,
		Check:       answersHold(strings.Contains, wants...),
	}
}

// logsRead is the Tool of the long_session task: it returns resultBytes of log
// lines for a part of a Run, the same every time. Its Effect is read.
func logsRead(resultBytes int) models.Tool {
	return testkit.MustTool(logsReadID, "Reads one part of a batch's log.", models.ToolEffectRead,
		func(_ context.Context, in struct {
			Run  int `json:"run" description:"the run's number"`
			Part int `json:"part" description:"the part of the log"`
		}) (string, error) {
			return logLines(in.Run, in.Part, resultBytes), nil
		})
}

// logLines is size bytes of log lines for a part of a Run, the same every time.
func logLines(run, part, size int) string {
	var b strings.Builder
	for line := 0; b.Len() < size; line++ {
		fmt.Fprintf(&b, "2026-10-25T10:%02d:%02dZ INFO batch-worker run=%d part=%d line=%04d charge settled, no retry needed, queue depth unchanged\n",
			part%clockUnit, line%clockUnit, run, part, line)
	}
	return b.String()[:size]
}

// clockUnit is the number of minutes in an hour and of seconds in a minute, for
// the timestamps of the log lines.
const clockUnit = 60

// RequestTokens estimates the tokens of a request the way the long_session
// task's fake Model and the workload driver both count them: the bytes a
// provider reads ÷ 4, which are the instruction, the Tools, and each Message's
// text, reasoning, Tool calls and the ID a result answers, a result's text once.
func RequestTokens(request models.ModelRequest) int {
	tools, _ := json.Marshal(request.Tools)
	n := len(request.SystemInstructions) + len(tools)
	for _, message := range core.ForModel(request.Messages) {
		n += len(models.TextOf(message)) + len(models.ReasoningOf(message))
		for _, call := range message.ToolCalls {
			n += len(call.ID) + len(call.ToolID) + len(call.Arguments)
		}
		if message.ToolResult != nil {
			n += len(message.ToolResult.CallID)
		}
	}
	return text.TokensOf(n)
}

// longRecap is what the fake Model answers when it is asked for a Recap.
const longRecap = "## What happened\n- the user asked for the logs of one batch after another; each was read in full\n## Key facts\n- the batches are numbered B-0001 and up, in the order of the runs"

var (
	longPrompt = regexp.MustCompile(`^Run (\d+):`)
	longCallID = regexp.MustCompile(`^call-(\d+)-(\d+)$`)
)

// longSessionModel plays the long_session task: each Run reads parts of its
// log, one a Turn.
type longSessionModel struct{ parts int }

// play answers a request, and reports what a provider reports: the request's
// tokens in, the reply's out.
func (m longSessionModel) play(request models.ModelRequest) testkit.Script {
	script := m.answer(request)
	out := 0
	for _, event := range script {
		out += text.TokensOf(len(event.Text))
		if event.ToolCall != nil {
			out += text.TokensOf(len(event.ToolCall.Arguments))
		}
	}
	script[len(script)-1].Usage = models.Usage{InputTokens: uint64(RequestTokens(request)), OutputTokens: uint64(out)}
	return script
}

func (m longSessionModel) answer(request models.ModelRequest) testkit.Script {
	if len(request.Messages) == 0 {
		return testkit.Text("Nothing to do.")
	}
	last := request.Messages[len(request.Messages)-1]
	prompt := testkit.PromptText(last)
	switch {
	case last.Role == models.RoleUser && text.IsRecapAsk(prompt):
		return testkit.Text(longRecap)
	case last.Role == models.RoleToolResult && last.ToolResult != nil:
		run, part, ok := longCall(last.ToolResult.CallID)
		if !ok {
			return testkit.Text("I lost my place.")
		}
		if part >= m.parts {
			return testkit.Text(fmt.Sprintf("Run %d done after %d reads.", run, part))
		}
		return readLog(run, part+1)
	}
	match := longPrompt.FindStringSubmatch(prompt)
	if match == nil {
		return testkit.Text("Which run?")
	}
	return readLog(number(match[1]), 1)
}

// longCall reads the Run and the part out of the ID that readLog gave a call.
func longCall(id models.ToolCallID) (run, part int, ok bool) {
	match := longCallID.FindStringSubmatch(string(id))
	if match == nil {
		return 0, 0, false
	}
	return number(match[1]), number(match[2]), true
}

// number is the value of digits, which a pattern has matched.
func number(digits string) int {
	n, _ := strconv.Atoi(digits)
	return n
}

// readLog calls the Tool for a part of a Run's log. The ID of the call says
// which, so the Model finds its place again after a compaction.
func readLog(run, part int) testkit.Script {
	return testkit.ToolCalls(models.ToolCall{
		ID:        models.ToolCallID(fmt.Sprintf("call-%d-%d", run, part)),
		ToolID:    logsReadID,
		Arguments: fmt.Appendf(nil, `{"run":%d,"part":%d}`, run, part),
	})
}
