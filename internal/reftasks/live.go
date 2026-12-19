package reftasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// idleReads is how many Tool Results of LongSessionResultBytes the history of
// IdleReturn holds: just past the 20,000 estimated tokens from which a Runner
// compacts an idle Session by default.
const idleReads = 4

const liveInstruction = "You read logs. " + LogsReadID + " returns one part of a log, and the part's first line gives the cursor of the next part. " +
	"Call the tool with each cursor in turn, one call at a time and with no other text, until a part gives a closing word. Then answer with that closing word alone."

// LiveLongSession is the long_session task for a real Model (M1, M3): one
// Session of Runs of LongSessionTurnsPerRun Turns, with the Tool Results, the
// window and the model's Recap of LongSessionRecapTask. turns is how many Turns
// it plays, rounded down to whole Runs; fewer than one Run's are one shorter
// Run, of 2 Turns or more.
//
// Each part of a log gives the cursor of the next, which a Model cannot guess,
// so it makes one Tool call a Turn. The last part gives the word that the
// answer must hold.
func LiveLongSession(turns int) Task {
	runs := max(turns/LongSessionTurnsPerRun, 1)
	reads := max(min(turns, LongSessionTurnsPerRun)-1, 1)
	prompts := make([]string, runs)
	for i := range prompts {
		prompts[i] = followPrompt(i + 1)
	}
	return Task{
		Name:        "live_long_session",
		Instruction: liveInstruction,
		Prompts:     prompts,
		Tools:       []models.Tool{logsFollow(reads)},
		Window:      LongSessionWindow,
		Recap:       true,
		Check: func(answers []string) error {
			if len(answers) != runs {
				return fmt.Errorf("got %d answers, want %d", len(answers), runs)
			}
			for i, answer := range answers {
				if want := closingWord(i + 1); !strings.Contains(answer, want) {
					return fmt.Errorf("answer %d = %q, want the closing word %q", i+1, answer, want)
				}
			}
			return nil
		},
	}
}

// IdleReturn is a Session whose user comes back after a pause (M2), for a real
// Model: the first prompt puts a history of 80 KB in the provider's cache, and
// the second follows after pause, which must be longer than the provider keeps
// its cache.
func IdleReturn(pause time.Duration) Task {
	return Task{
		Name:        "idle_return",
		Instruction: "The log reads in the history are complete. Acknowledge each new message with the word it requests.",
		History:     logsHistory(),
		Prompts:     []string{`Reply with the literal word "ready" only.`, `Reply with the literal word "back" only.`},
		Tools:       []models.Tool{logsFollow(1)},
		Window:      LongSessionWindow,
		Recap:       true,
		Pause:       pause,
		Check:       answerMentions("back"),
	}
}

// IdleReturnCompacted is IdleReturn with the Session compacted during the
// pause, with the model's Recap.
func IdleReturnCompacted(pause time.Duration) Task {
	task := IdleReturn(pause)
	task.Name, task.CompactInPause = "idle_return_compacted", true
	return task
}

// logsHistory is idleReads Runs, each of which read a log of one part.
func logsHistory() []models.Message {
	var messages []models.Message
	for run := 1; run <= idleReads; run++ {
		callID := models.ToolCallID(fmt.Sprintf("history-call-%d", run))
		arguments, _ := json.Marshal(map[string]string{"cursor": cursorOf(run, 1)})
		call := models.Message{Role: models.RoleAssistant, StopReason: models.StopReasonToolCalls, ToolCalls: []models.ToolCall{
			{ID: callID, ToolID: LogsReadID, Arguments: arguments},
		}}
		content := []models.ContentPart{{Kind: models.ContentKindText, Text: logPart(run, 1, 1)}}
		result := models.Message{Role: models.RoleToolResult, Parts: content, ToolResult: &models.ToolResult{
			CallID: callID, Status: models.ToolResultStatusOK, Executed: true,
		}}
		answer := models.AssistantMessage(closingWord(run))
		answer.StopReason = models.StopReasonEndTurn
		messages = append(messages, models.UserMessage(followPrompt(run)), call, result, answer)
	}
	for i := range messages {
		messages[i].ID = models.MessageID(fmt.Sprintf("history-%d", i+1))
	}
	return messages
}

// logsFollow is the Tool of the live tasks: it returns the part of a log that a
// cursor names, the same every time. A log has the given number of parts.
func logsFollow(parts int) models.Tool {
	tool, err := models.NewFuncTool(LogsReadID, "Reads one part of a log.",
		func(_ context.Context, in struct {
			Cursor string `json:"cursor" description:"the cursor of the part, copied exactly"`
		}) (string, error) {
			var run, part int
			_, _ = fmt.Sscanf(in.Cursor, "%d-%d-", &run, &part)
			if part < 1 || part > parts || in.Cursor != cursorOf(run, part) {
				return "", errors.New("unknown cursor: copy the cursor exactly as it was given")
			}
			return logPart(run, part, parts), nil
		})
	if err != nil {
		panic(err)
	}
	return models.ToolWithEffect(tool, models.ToolEffectRead)
}

// logPart is one part of the log of a Run, LongSessionResultBytes long. Its
// first line gives the next cursor, or the closing word at the last part.
func logPart(run, part, parts int) string {
	first := "next cursor: " + cursorOf(run, part+1) + "\n"
	if part == parts {
		first = "closing word: " + closingWord(run) + "\n"
	}
	return first + logLines(run, part, LongSessionResultBytes-len(first))
}

func followPrompt(run int) string {
	return "Read the log that starts at cursor " + cursorOf(run, 1) + " to its end."
}

// cursorOf names a part of the log of a Run. Its last field is a hash, so a
// Model has to read it and cannot count on from the cursor before.
func cursorOf(run, part int) string {
	return fmt.Sprintf("%d-%d-%s", run, part, hashOf("cursor", run, part))
}

// closingWord is what the last part of the log of a Run gives.
func closingWord(run int) string { return "done-" + hashOf("closing", run, 0) }

func hashOf(kind string, run, part int) string {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%s/%d/%d", kind, run, part)
	return fmt.Sprintf("%08x", h.Sum32())
}
