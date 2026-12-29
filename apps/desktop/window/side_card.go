package window

import (
	"cmp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The values of how much a card of the sidebar says, in Prefs.SideSize.
// sideUsual is the one of a person who chose none.
const (
	sideFull    = "full"
	sideCompact = "compact"
	sideMinimal = "minimal"
	sideUsual   = sideFull
)

// sideSizes are the sizes of the sidebar's cards, in the order the panel offers
// them.
var sideSizes = []choice{{value: sideFull, label: "Full"}, {value: sideCompact, label: "Compact"}, {value: sideMinimal, label: "Minimal"}}

// cardState is what a conversation's card says of it. A later state asks more
// of the person than one before it, and a folded group says the latest of its
// conversations'.
type cardState int

const (
	// cardIdle is a conversation with nothing new to say.
	cardIdle cardState = iota
	// cardRunning is one with a Run in flight.
	cardRunning
	// cardDone and cardFailed are how a Run ended whose result the person has
	// not looked at.
	cardDone
	cardFailed
	cardStates
)

// cardSigns gives each state its name, mark color and background.
var cardSigns = [cardStates]struct {
	sign

	ground style.Color
}{
	cardIdle:    {name: "Idle", ink: colors.muted, ground: style.RGBA(0, 0, 0, 0)},
	cardRunning: {name: "Running", ink: colors.running, ground: colors.runningSoft},
	cardDone:    {name: "Done", ink: colors.ok, ground: colors.okSoft},
	cardFailed:  {name: "Failed", ink: colors.bad, ground: colors.badSoft},
}

// stateOf is the state of a Session's card, given p, the Prefs that say which
// results the person looked at. A Run the person stopped is nothing new.
func stateOf(s contract.SessionInfo, p Prefs, now time.Time) cardState {
	switch {
	case s.Running:
		return cardRunning
	case s.Last == nil || p.looked(s.ID, s.Last.EndedAt, now):
		return cardIdle
	}
	switch core.RunStatus(s.Last.Status) {
	case core.RunStatusCompleted:
		return cardDone
	case core.RunStatusFailed, core.RunStatusDeadlineExceeded:
		return cardFailed
	}
	return cardIdle
}

// lineKind is how a line under a card's title looks.
type lineKind int

const (
	// lineNone is no line.
	lineNone lineKind = iota
	// linePlace names the folder or the Workspace, small and muted.
	linePlace
	// lineState is in the color of the card's state.
	lineState
	// lineQuiet is one muted line, and lineText up to two lines of text.
	lineQuiet
	lineText
)

// cardLine is one line under a card's title, and what stands at its end:
// words, or the pin of a pinned card.
type cardLine struct {
	kind      lineKind
	text, end string
	pin       bool
}

// cardLinesMost is the most lines a card has under its title.
const cardLinesMost = 5

// cardFacts is what one card shows. It holds only values that can be compared,
// so that a card is drawn again only as what it shows changes.
type cardFacts struct {
	state cardState
	title string
	// since is the time the card's age is counted from, and zero for a card
	// that shows none.
	since time.Time
	lines [cardLinesMost]cardLine
	// minimal says the card is drawn at the smallest size, which says its
	// state in the color of its age.
	minimal bool
}

// cardSource is what a card is made from: its Session, the state of it, what
// its Run does, which the card of a running one alone reads, the name of
// the place it works in, or "", whether it stands under Pinned, and how many
// background tasks of its conversation run.
type cardSource struct {
	session contract.SessionInfo
	state   cardState
	live    liveFacts
	place   string
	pinned  bool
	tasks   int
}

// sizeIn is the size the card is drawn at in a fold. A card is quiet while
// it is idle and no background task of its conversation runs.
func (c cardSource) sizeIn(f cardFold) string {
	if c.tasks > 0 {
		return f.busy
	}
	return f.size(c.state)
}

// tasksLine says how many background tasks of the conversation run, and nothing
// when none does.
func (c cardSource) tasksLine() cardLine {
	if c.tasks == 0 {
		return cardLine{}
	}
	return cardLine{kind: lineQuiet, text: plural(c.tasks, "background task")}
}

// facts are what the card shows at a size.
func (c cardSource) facts(size string) cardFacts {
	f := cardFacts{state: c.state, title: titleOf(c.session), since: c.session.UpdatedAt, minimal: size == sideMinimal}
	if c.state == cardRunning {
		f.since = c.live.since
	}
	n := 0
	for _, line := range c.lines(size) {
		if line.text != "" {
			f.lines[n] = line
			n++
		}
	}
	return f
}

// lines are the lines under the card's title at a size. One with no text is
// left out of the card.
func (c cardSource) lines(size string) []cardLine {
	place, tasks := cardLine{kind: linePlace, text: c.place, pin: c.pinned}, c.tasksLine()
	switch size {
	case sideFull:
		word := cardLine{kind: lineState, text: cardSigns[c.state].name}
		switch c.state {
		case cardRunning:
			word.text = c.live.doing
			return []cardLine{place, word, {kind: lineQuiet, text: c.live.progress()}, tasks, {kind: lineText, text: c.live.text}}
		case cardIdle:
			return []cardLine{place, tasks, {kind: lineQuiet, text: c.result()}}
		}
		return []cardLine{place, word, tasks, {kind: lineText, text: c.result()}}
	case sideCompact:
		switch c.state {
		case cardRunning:
			return []cardLine{place, {kind: lineState, text: c.live.doing, end: c.live.count()}}
		case cardIdle:
			return []cardLine{place, tasks}
		}
		return []cardLine{place, {kind: lineText, text: c.result()}}
	}
	return nil
}

// result is what the last Run came to: why it failed while that is new, else
// what the model wrote last.
func (c cardSource) result() string {
	switch last := c.session.Last; {
	case last == nil:
		return ""
	case c.state == cardFailed:
		return failureText(*last)
	default:
		return oneLine(last.Reply)
	}
}

// failures are the words for why a Run failed, by the code of its error.
var failures = map[string]string{
	contract.CauseInterrupted:               "Interrupted.",
	string(models.CodeModelFailure):         "The model could not answer.",
	string(models.CodeModelProtocolFailure): "The model could not answer.",
	string(models.CodeContextOverflow):      "The conversation is too long for the model.",
	string(models.CodeLimitExceeded):        "Stopped at its limit.",
	string(models.CodeStoreFailure):         "The conversation could not be saved.",
}

// failureText says why a Run failed in the person's words, and never by its
// code.
func failureText(run contract.LastRun) string {
	if core.RunStatus(run.Status) == core.RunStatusDeadlineExceeded {
		return "Ran out of time."
	}
	return cmp.Or(failures[run.Error], "Something went wrong.")
}

// cardTextMost is how much of a text a card reads, in bytes: more than its two
// lines hold.
const cardTextMost = 600

// oneLine is the start of a text of the model as a card writes it: without the
// marks of its Markdown, and with one space for any white space, and none where
// the white space stood beside Chinese or Japanese text, which no space parts.
// Korean is written with a space between its words, and keeps them.
func oneLine(md string) string {
	if len(md) > cardTextMost {
		md = strings.ToValidUTF8(md[:cardTextMost], "")
	}
	var line strings.Builder
	last := rune(0)
	for word := range strings.FieldsSeq(plainText(md)) {
		first, _ := utf8.DecodeRuneInString(word)
		if last != 0 && !isWide(last) && !isWide(first) {
			line.WriteByte(' ')
		}
		line.WriteString(word)
		last, _ = utf8.DecodeLastRuneInString(word)
	}
	return line.String()
}

// Where the punctuation of the wide scripts stands: the symbols and
// punctuation of CJK, and the forms of full width.
const (
	cjkPunctuationFrom, cjkPunctuationTo = 0x3000, 0x303F
	fullWidthFrom, fullWidthTo           = 0xFF00, 0xFFEF
)

// isWide reports whether r is a character of a script written with no space
// between words, or the punctuation that goes with one.
func isWide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo) ||
		(r >= cjkPunctuationFrom && r <= cjkPunctuationTo) || (r >= fullWidthFrom && r <= fullWidthTo)
}

// count is how far the plan is in a few characters, and "" without steps.
func (l liveFacts) count() string {
	if l.steps.all == 0 {
		return ""
	}
	return l.steps.tight()
}

// progress is how far the plan is and the step a card names, which is none once
// every step is done, and "" without steps.
func (l liveFacts) progress() string {
	if l.steps.all == 0 {
		return ""
	}
	if l.steps.n == l.steps.all {
		return l.steps.words()
	}
	return l.steps.words() + " · " + l.step
}
