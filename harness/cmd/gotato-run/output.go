package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/core"
)

// renderer writes what the Events of the Runs say, in the form the person
// asked for.
type renderer interface {
	// render takes the next Event, in order.
	render(core.Event) error
}

// renderer is the renderer of the output the options ask for: a line of JSON
// for each Event, or the final answer of each Run as text.
func (o options) renderer(out io.Writer) renderer {
	if o.json {
		return jsonRenderer{out: out}
	}
	return &textRenderer{out: out}
}

// jsonRenderer writes each Event as a line of JSON.
type jsonRenderer struct{ out io.Writer }

// render writes the Event as a line of JSON.
func (r jsonRenderer) render(event core.Event) error {
	line, err := core.MarshalEvent(event)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(r.out, "%s\n", line)
	return err
}

// textRenderer writes the final answer of each Run that completed, as text
// and a newline, and nothing else.
type textRenderer struct {
	out io.Writer
	// reply is the text of the reply that is streaming now.
	reply strings.Builder
}

// render collects the text of a reply, starts over at each reply, and writes
// the last one when its Run ends as completed.
func (r *textRenderer) render(event core.Event) error {
	switch e := event.(type) {
	case core.ReplyStarted:
		r.reply.Reset()
	case core.TextDelta:
		r.reply.WriteString(e.Text)
	case core.RunEnded:
		defer r.reply.Reset()
		if e.Status == core.RunStatusCompleted {
			_, err := fmt.Fprintf(r.out, "%s\n", r.reply.String())
			return err
		}
	}
	return nil
}
