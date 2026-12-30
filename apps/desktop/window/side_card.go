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
	// cardRunning is one with a Run in flight, or with sub-agents that work on after
	// it.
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
	cardRunning: {name: "Running", mark: iconNow, ink: colors.running, ground: colors.runningSoft},
	cardDone:    {name: "Done", mark: iconCheck, ink: colors.ok, ground: colors.okSoft},
	cardFailed:  {name: "Failed", mark: iconAlert, ink: colors.bad, ground: colors.badSoft},
}

// atWork reports whether there is more to come of a Session by itself: a Run goes, or
// a sub-agent whose report is still to come.
func atWork(s contract.SessionInfo) bool { return s.Running || s.Helpers > 0 }

// stateOf is the state of a Session's card, given p, the Prefs that say which
// results the person looked at. A Run the person stopped is nothing new.
func stateOf(s contract.SessionInfo, p Prefs, now time.Time) cardState {
	switch {
	case atWork(s):
		return cardRunning
	case s.Last == nil || p.looked(s.ID, s.Last.EndedAt, now):
		return cardIdle
	}
	return resultState(s.Last.Status)
}

func resultState(status string) cardState {
	switch core.RunStatus(status) {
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
	// linePlace names the source when a card appears outside its group.
	linePlace
	// lineState is in the color of the card's state.
	lineState
	// lineQuiet is one muted line, and lineText up to two lines of text.
	lineQuiet
	lineText
)

// cardLine is one line under a card's title. A place has its icon on the left.
// steps is how far the plan is, which a grid at the end of the line shows.
type cardLine struct {
	kind  lineKind
	text  string
	icon  symbol
	steps outOf
}

// empty says that the line has nothing to show.
func (l cardLine) empty() bool { return l.text == "" && l.steps.all == 0 }

// underRows says that the line stands under the rows of the card. The place
// stands in the first of them.
func (l cardLine) underRows() bool { return l.kind != lineNone && l.kind != linePlace }

// cardLinesMost is the most lines a card has under its title.
const cardLinesMost = 4

// cardFacts is what one card shows. It holds only values that can be compared,
// so that a card is drawn again only as what it shows changes.
type cardFacts struct {
	state    cardState
	title    string
	status   sign
	values   sideValues
	activity string
	steps    outOf
	lines    [cardLinesMost]cardLine
	minimal  bool
	paused   bool
}

// cardSource holds the Session, its state and activity, and the details to
// show on a card. The place and its icon appear outside the place's group.
type cardSource struct {
	session   contract.SessionInfo
	state     cardState
	live      liveFacts
	place     string
	placeIcon symbol
	tasks     int
	now       time.Time
	details   sideDetail
	exchanges int
	known     bool
	share     float64
}

// sizeIn is the size the card is drawn at in a fold. A card is quiet while
// it is idle and no background task of its conversation runs.
func (c cardSource) sizeIn(f cardFold) string {
	if c.tasks > 0 {
		return f.busy
	}
	return f.size(c.state)
}

// behindLine says what goes on beside the Run: the sub-agents and the background
// tasks of the conversation. It says nothing when there are none.
func (c cardSource) behindLine() cardLine {
	var parts []string
	// Without a Run the line of the work names them.
	if n := c.session.Helpers; n > 0 && c.session.Running {
		parts = append(parts, plural(n, "sub-agent"))
	}
	if c.tasks > 0 {
		parts = append(parts, plural(c.tasks, "background task"))
	}
	return cardLine{kind: lineQuiet, text: strings.Join(parts, " · ")}
}

// facts are what the card shows at a size.
func (c cardSource) facts(size string) cardFacts {
	minimal := size == sideMinimal
	f := cardFacts{
		state: c.state, title: titleOf(c.session), status: c.statusMark(),
		minimal: minimal, paused: c.session.Pause == contract.PausePaused, values: c.values(size), steps: c.live.steps,
	}
	if c.state == cardRunning && !f.paused && (minimal || c.live.hasStep()) {
		f.activity = c.live.doing
	}
	n := 0
	for _, line := range c.lines(size) {
		if !line.empty() {
			f.lines[n] = line
			n++
		}
	}
	return f
}

// place is the line that names the card's place, and none on a card that stands
// under the header of it.
func (f cardFacts) place() cardLine {
	if first := f.lines[0]; first.kind == linePlace {
		return first
	}
	return cardLine{}
}

// lines are the lines under the card's title at a size, its place first. An empty
// one is left out of the card.
func (c cardSource) lines(size string) []cardLine {
	if size == sideMinimal {
		return nil
	}
	place, behind := cardLine{kind: linePlace, text: c.place, icon: c.placeIcon}, c.behindLine()
	if c.state == cardRunning {
		work := c.workLine()
		if size == sideCompact {
			return []cardLine{place, work}
		}
		return []cardLine{place, work, behind, {kind: lineQuiet, text: c.live.text}}
	}
	if c.state == cardIdle {
		if size == sideCompact {
			return []cardLine{place, behind}
		}
		return []cardLine{place, behind, {kind: lineQuiet, text: c.result()}}
	}
	result := cardLine{kind: lineText, text: c.result()}
	if size == sideCompact {
		return []cardLine{place, result}
	}
	return []cardLine{place, behind, result}
}

// workLine says what the Run does: the step under way, or its activity when no
// step is left.
func (c cardSource) workLine() cardLine {
	work := cardLine{kind: lineState, text: c.live.doing, steps: c.live.steps}
	if c.session.Pause == contract.PausePaused {
		work.text = ""
	}
	if c.live.hasStep() {
		work.text = c.live.step
	}
	return work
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

func (l liveFacts) hasStep() bool { return l.step != "" && l.steps.n < l.steps.all }
