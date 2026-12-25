package timeline

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// step is what a reply wrote between two of its tool calls: its thinking Item,
// a reply Item for each stretch of what it says to the person, and what its
// kept parts add up to.
type step struct {
	// calls is how many of the reply's calls the model had made before it.
	calls    int
	thinking *Item
	// since is when the thinking began, and thought says that it ended.
	since         time.Time
	thought       bool
	pieces        []piece
	kept          []said
	keptReasoning string
}

// stretch tells one run of what a step says to the person from the next: the
// phase its provider gave it, if any, and whether it is a note, which the
// provider keeps with the reasoning.
type stretch struct {
	given models.TextPhase
	note  bool
}

// piece is a stretch of a step and its Item.
type piece struct {
	stretch

	item *Item
}

// said is a stretch of a step and its text.
type said struct {
	stretch

	text string
}

// tell adds text to what a step said: to its last stretch, or as the next one.
func tell(told []said, in stretch, text string) []said {
	n := len(told)
	switch {
	case n > 0 && told[n-1].stretch == in:
		told[n-1].text += text
	case !blank(text):
		told = append(told, said{stretch: in, text: text})
	}
	return told
}

// blank reports whether text begins no stretch: some models write an empty line
// between two calls.
func blank(text string) bool { return strings.TrimSpace(text) == "" }

// labelLast gives the last piece the phase its provider named only after its text.
func (st *step) labelLast(phase models.TextPhase) {
	n := len(st.pieces)
	if phase == "" || n == 0 || st.pieces[n-1].stretch != (stretch{}) {
		return
	}
	last := &st.pieces[n-1]
	last.given, last.item.Phase, last.item.Labeled = phase, phase, true
}

// endThinking ends the step's thinking as something follows it, and fixes how
// long it thought, once.
func (st *step) endThinking(at time.Time) {
	if st.thinking == nil {
		return
	}
	st.thinking.Streaming = false
	if st.thought {
		return
	}
	st.thought = true
	if !st.since.IsZero() {
		st.thinking.Elapsed = at.Sub(st.since)
	}
}

// end ends the step: nothing of it streams any more.
func (st *step) end(at time.Time) {
	st.endThinking(at)
	for _, p := range st.pieces {
		p.item.Streaming = false
	}
}

// keep adds a kept part to what the parts before it add up to.
func (st *step) keep(e core.ReplyPartKept) {
	if e.Phase == models.TextPhaseCommentary {
		st.kept = tell(st.kept, stretch{given: e.Phase, note: true}, e.Reasoning)
	} else {
		st.keptReasoning += e.Reasoning
	}
	st.kept = tell(st.kept, stretch{given: e.Phase}, e.Text)
}

// withNotes is told, the texts of a cut-off reply, with the notes that were
// heard among them: its Message leaves them out with the reasoning.
func (st *step) withNotes(told []said) []said {
	var out []said
	for _, p := range st.pieces {
		switch {
		case p.note:
			out = append(out, said{stretch: p.stretch, text: p.item.Text})
		case len(told) > 0:
			out, told = append(out, told[0]), told[1:]
		}
	}
	return append(out, told...)
}

// items are the Items of the step.
func (st *step) items() []*Item {
	var out []*Item
	if st.thinking != nil {
		out = append(out, st.thinking)
	}
	for _, p := range st.pieces {
		out = append(out, p.item)
	}
	return out
}

// thinkingOf is the reasoning the model wrote for itself in the step of m
// after that many calls.
func thinkingOf(m models.Message, calls int) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.AfterCalls == calls && p.Kind == models.ContentKindReasoning && p.Phase != models.TextPhaseCommentary {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// saidIn is what the step of m after that many calls says to the person: its
// text, and the notes a provider keeps with the reasoning, each a paragraph of
// its own.
func saidIn(m models.Message, calls int) []said {
	var out []said
	for _, p := range m.Parts {
		in, text := stretch{given: p.Phase}, p.Text
		switch {
		case p.AfterCalls != calls:
			continue
		case p.Kind == models.ContentKindText:
		case p.Kind == models.ContentKindReasoning && p.Phase == models.TextPhaseCommentary:
			in.note = true
			if len(out) > 0 && out[len(out)-1].stretch == in {
				text = "\n\n" + text
			}
		default:
			continue
		}
		out = tell(out, in, text)
	}
	return out
}
