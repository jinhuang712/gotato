package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/models"
)

// renderer receives Events in order until the watch stops.
type renderer interface {
	render(event core.Event) error
}

type receipt struct {
	SessionID string         `json:"session_id"`
	Temporary bool           `json:"temporary"`
	Status    core.RunStatus `json:"status"`
	Answer    string         `json:"answer"`
	Runs      []runReceipt   `json:"runs"`
	Error     string         `json:"error,omitempty"`
}

type runReceipt struct {
	RunID      models.RunID     `json:"run_id"`
	Status     core.RunStatus   `json:"status"`
	Answer     string           `json:"answer"`
	Turns      uint32           `json:"turns"`
	ToolCalls  uint32           `json:"tool_calls"`
	ElapsedMS  float64          `json:"elapsed_ms"`
	Usage      models.Usage     `json:"usage"`
	Cause      models.ErrorCode `json:"cause,omitempty"`
	Error      string           `json:"error,omitempty"`
	StopReason string           `json:"stop_reason,omitempty"`
}

type runOutput struct {
	out       io.Writer
	format    format
	path      string
	reply     strings.Builder
	completed bool
	result    receipt
	warn      func(message string)
}

func (o *options) renderer(out io.Writer) renderer {
	r, _ := o.outputFor(out, "", func(string) {})
	return r
}

// outputFor returns the live renderer and the final write once the watch stops.
// warn takes what a reader of the text alone would miss.
func (o *options) outputFor(out io.Writer, session string, warn func(message string)) (renderer, func(error) error) {
	r := &runOutput{out: out, format: o.format, path: o.output, warn: warn,
		result: receipt{SessionID: session, Temporary: o.temporary, Runs: []runReceipt{}},
	}
	return r, r.finish
}

func (r *runOutput) render(event core.Event) error {
	if r.format == formatJSONL {
		if r.path == "" {
			return writeEvent(r.out, event)
		}
		return errors.Join(r.collect(event), writeEvent(r.out, event))
	}
	return r.collect(event)
}

func (r *runOutput) collect(event core.Event) error {
	switch e := event.(type) {
	case core.ReplyStarted:
		r.reply.Reset()
	case core.TextDelta:
		r.reply.WriteString(e.Text)
	case core.ReplyEnded:
		// [DATA-LOSS] the watch can miss deltas on reconnect. The committed Message has the whole reply.
		r.reply.Reset()
		r.reply.WriteString(models.TextOf(e.Message))
	case core.RunEnded:
		defer r.reply.Reset()
		return r.end(e)
	}
	return nil
}

func writeEvent(out io.Writer, event core.Event) error {
	line, err := core.MarshalEvent(event)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n", line)
	return err
}

func (r *runOutput) end(e core.RunEnded) error {
	var answer string
	r.result.Status = e.Status
	completed := e.Status == core.RunStatusCompleted
	if completed {
		answer = r.reply.String()
		r.completed = true
		r.result.Answer = answer
	}
	switch r.format {
	case formatJSONL:
	case formatJSON:
		r.result.Runs = append(r.result.Runs, runReceipt{
			RunID: e.RunID, Status: e.Status, Answer: answer, Turns: e.Turns, ToolCalls: e.ToolCalls,
			ElapsedMS: e.ElapsedMS, Usage: e.Usage, Cause: e.Cause, Error: e.Error, StopReason: e.StopReason,
		})
	default:
		if completed {
			if answer == "" {
				r.warn("the model ended without a reply")
			}
			_, err := fmt.Fprintln(r.out, answer)
			return err
		}
	}
	return nil
}

func (r *runOutput) finish(err error) error {
	if r.path != "" && r.completed {
		err = errors.Join(err, writeAnswer(r.path, r.result.Answer))
	}
	if r.format != formatJSON {
		return err
	}
	if err != nil {
		r.result.Error = err.Error()
		switch exitCode(err) {
		case exitTimeout:
			r.result.Status = core.RunStatusDeadlineExceeded
		case exitInterrupted:
			r.result.Status = core.RunStatusCanceled
		default:
			if r.result.Status == "" || r.result.Status == core.RunStatusCompleted {
				r.result.Status = core.RunStatusFailed
			}
		}
	}
	return errors.Join(err, json.NewEncoder(r.out).Encode(r.result))
}

// answerMode is that of a new answer file. One that is there keeps its own.
const answerMode = 0o600

// writeAnswer puts the answer in the file at path.
//
// [DATA-LOSS] an answer that is there is replaced only by a whole new one.
func writeAnswer(path, answer string) error {
	mode := os.FileMode(answerMode)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return atomicfile.Write(path, []byte(answer), mode)
}
