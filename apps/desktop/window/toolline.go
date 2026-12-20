package window

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a tool call's line, in points.
const (
	// toolRow is the height of the line, and toolPad the room inside the
	// block that unfolds under it.
	toolRow = 22
	toolPad = 12
	// toolIconSize is the size of the icon a tool's line starts with.
	toolIconSize = 14
	// toolBodyMax is the tallest the unfolded block gets before it scrolls.
	toolBodyMax = 280
)

// toolLine builds one tool call where it happened, as one line of text:
// what was done, what it was done to, and a fact about how it went. A click
// unfolds what came back. The line has no ground, no mark and no button
// that approves anything.
func (a *App) toolLine(cv *conversation, it *timeline.Item) {
	// At the verbose level a call shows unfolded, and a click folds it.
	open := func() bool { return cv.open.Has(it.ID) != (a.detail() == detailVerbose) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
		line := ui.ButtonBase().Key("tool-" + it.ID).Group().Style(s.Height(toolRow))
		line.Children(func() { a.toolWords(cv, it.ID, it.Tool, open) })
		a.toolMenu(line, cv, it, open)
		line.OnClick(func() {
			cv.toggle(it.ID)
		})
	}, func() { a.toolBody(cv, it) })
}

// toolWords builds a tool call's line, the item id: the icon of the tool, the
// target in the code font, and the fact at the end when there is one. A tool
// with no icon of its own shows a plug and its name. They follow the call as
// it runs and ends, and the name and the target mark the matches of the find
// field. Nothing of the line pulses, since only the live line of the Run does.
func (a *App) toolWords(cv *conversation, id string, t *timeline.ToolCall, open func() bool) {
	state := func() timeline.ToolState {
		cv.state()
		return t.State
	}
	verb := func() string {
		cv.state()
		return toolVerb(t)
	}
	strong, soft := a.toolLook(cv, t, open)
	glyph, known := toolIcons[t.ToolID]
	if !known {
		glyph = iconToolOther
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
		a.toolMark(glyph, verb, strong)
		if !known {
			ui.Spans(func() []ui.Span { return a.foundSpans(cv, id, "", verb()) }).Style(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
		}
		recap := func() string {
			cv.state()
			return toolRecap(t)
		}
		ui.Show(func() bool { return recap() != "" }, func() {
			// The target gives way first: the recap says what the call is for.
			ui.Text(recap).Style(s.FontSize(sizeUI), strong, s.SingleLine(true), s.NoShrink(true))
		})
		// A tool with no target draws none: an empty one would still count
		// as an item of the row and double the gap before the fact. At the
		// brief level the tool call recap stands for the target.
		ui.Show(func() bool {
			cv.state()
			return t.Summary != "" && (recap() == "" || a.detail() == detailDefault)
		}, func() { a.toolTarget(cv, id, t, soft) })
		meta := s.Of(s.FontSize(sizeCaption), soft, s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
		ui.Show(func() bool { return state() == timeline.ToolRunning && !t.Started.IsZero() }, func() {
			ui.Text(a.ticking(func() time.Time { return t.Started })).Style(meta)
		}, func() {
			fact := func() string {
				cv.state()
				return toolMeta(t)
			}
			ui.Text(fact).Hidden(func() bool { return fact() == "" }).Style(meta)
		})
	})
}

// toolTarget builds the target of a tool call's line, the item id, in the
// code font, marking the matches of the find field. The path of a tool whose
// target is one file is a link of its own inside the line: MyGo gives a
// click to the innermost button alone, so a click on the path opens the file
// and leaves the fold, and a click on the rest of the line folds it.
func (a *App) toolTarget(cv *conversation, id string, t *timeline.ToolCall, soft s.Attr) {
	target := func() ui.Element {
		return ui.Spans(func() []ui.Span {
			cv.state()
			return a.foundSpans(cv, id, toolLead(t), t.Summary)
		}).Style(s.Font("monospace"), s.FontSize(sizeCode), soft, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	}
	if !slices.Contains(fileTools, t.ToolID) {
		target()
		return
	}
	path := func() string {
		cv.state()
		return t.Summary
	}
	ui.ButtonBase().Key("tool-path-"+id).Label(path).FocusRing(false).
		Style(s.Shrink(1), s.MinWidth(0), s.Justify(s.Start), s.Cursor(s.CursorPointer)).
		OnClick(func() { a.openToolFile(cv, t) }).
		Children(func() { target().Style(s.Hover(s.Underline(true))) })
}

// detailLevel is how much of each tool call a conversation shows: at the
// brief level its tool call recap alone, at the default one the recap and
// the target, at the verbose one the recap with the call unfolded as a code
// editor shows a file. It is the index of its value in details.
type detailLevel int

// The detail levels.
const (
	detailBrief detailLevel = iota
	detailDefault
	detailVerbose
)

// detail is the detail level the person chose on the Appearance page.
func (a *App) detail() detailLevel {
	if i := slices.Index(details, a.prefs.Get().Detail); i >= 0 {
		return detailLevel(i)
	}
	return detailDefault
}

// toolRecap is the tool call recap the model wrote in the call, or "".
func toolRecap(t *timeline.ToolCall) string {
	var args contract.ToolCallRecapArgs
	if json.Unmarshal(t.Args, &args) != nil {
		return ""
	}
	return args.ToolCallRecap
}

// fullCommand is the whole command of a bash call, which its line cuts to
// its first line, or "" for any other call.
func fullCommand(t *timeline.ToolCall) string {
	var args contract.BashArgs
	if t.ToolID != contract.ToolBash || json.Unmarshal(t.Args, &args) != nil {
		return ""
	}
	return args.Command
}

// fullTarget is the whole target of a call: a bash call's command after a
// prompt sign, and the summary of any other.
func fullTarget(t *timeline.ToolCall) string {
	if command := fullCommand(t); command != "" {
		return "$ " + command
	}
	return t.Summary
}

// fileTools are the tools whose target is one file.
var fileTools = []string{contract.ToolRead, contract.ToolWrite, contract.ToolEdit, contract.ToolView}

// toolFile is the file a tool call names, as a path the system finds: the
// path its result states, or its target, against the conversation's folder
// when it is relative. It is "" for a tool whose target is no one file, and
// for a relative target of a conversation with no folder.
func (a *App) toolFile(cv *conversation, t *timeline.ToolCall) string {
	if !slices.Contains(fileTools, t.ToolID) || t.Summary == "" {
		return ""
	}
	if path := t.Metadata[contract.MetaPath]; filepath.IsAbs(path) {
		return path
	}
	if filepath.IsAbs(t.Summary) {
		return t.Summary
	}
	info, ok := a.session(cv.id)
	if !ok || info.Workspace == "" {
		return ""
	}
	return filepath.Join(info.Workspace, t.Summary)
}

// openToolFile opens the file a tool call names as openFile opens a file
// handed over: a picture, and any other file in the Finder.
func (a *App) openToolFile(cv *conversation, t *timeline.ToolCall) {
	if path := a.toolFile(cv, t); path != "" {
		a.openFile(handed{Path: path})
	}
}

// toolMark builds the icon a tool's line starts with, in the verb's color. The
// verb is its tip under the pointer and its label for assistive technology.
func (a *App) toolMark(glyph *ui.SVG, verb func() string, strong s.Attr) {
	size := s.Of(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Center))
	ui.Icon(glyph).Label(verb).Tooltip(verb).Style(size, strong)
}

// toolLook is the colors of a tool call's line, of its verb and of the rest
// of it, as toolInks gives them for the call's state and whether it is
// unfolded, and the lit colors while the pointer is on the line.
func (a *App) toolLook(cv *conversation, t *timeline.ToolCall, open func() bool) (verb, rest s.Attr) {
	look := func(pick func(ink, soft s.Color) s.Color) s.Attr {
		return s.Of(
			s.TextColor(func() s.Color {
				cv.state()
				return pick(a.toolInks(t, open()))
			}),
			s.When(func() bool {
				cv.state()
				return !failed(t)
			}, s.GroupHover(s.TextColor(pick(a.toolInks(t, true))))),
		)
	}
	return look(func(ink, _ s.Color) s.Color { return ink }), look(func(_, soft s.Color) s.Color { return soft })
}

// failed reports whether a tool call failed or was blocked, which its line
// shows in red.
func failed(t *timeline.ToolCall) bool {
	return t.State == timeline.ToolFailed || t.State == timeline.ToolBlocked
}

// toolInks are the colors of a line's verb and of the rest of it: muted,
// one step stronger under the pointer or unfolded, and red for a call that
// failed.
func (a *App) toolInks(t *timeline.ToolCall, lit bool) (ink, soft s.Color) {
	switch {
	case failed(t):
		return a.look.bad, a.look.bad
	case lit:
		return a.look.text, a.look.text2
	default:
		return a.look.text2, a.look.muted
	}
}

// toolVerbs are the words for what each tool did and, while it runs, does.
// A tool with no entry is named by its ID.
var toolVerbs = map[string][2]string{
	contract.ToolRead:      {"Read", "Reading"},
	contract.ToolWrite:     {"Wrote", "Writing"},
	contract.ToolEdit:      {"Edited", "Editing"},
	contract.ToolBash:      {"Ran", "Running"},
	contract.ToolView:      {"Viewed", "Viewing"},
	contract.ToolWebSearch: {"Searched the web for", "Searching the web for"},
	contract.ToolWebFetch:  {"Read", "Reading"},
	contract.ToolLoadSkill: {"Loaded skill", "Loading skill"},
}

// toolVerb is the word a tool call's line starts with: for a tool with no
// verb of its own, its name in words.
func toolVerb(t *timeline.ToolCall) string {
	verbs, ok := toolVerbs[t.ToolID]
	if !ok {
		return toolName(t.ToolID)
	}
	if t.State == timeline.ToolPending || t.State == timeline.ToolRunning {
		return verbs[1]
	}
	return verbs[0]
}

// toolMeta is the short fact at the end of a line: how a call that did not
// complete ended, the lines a change added and removed, a command's exit
// code, or how long a slow call took. A call that went well and fast says
// nothing, and so does one still to end, whose line counts its seconds
// itself.
func toolMeta(t *timeline.ToolCall) string {
	switch t.State {
	case timeline.ToolPending, timeline.ToolRunning:
		return ""
	case timeline.ToolCanceled:
		return "stopped"
	case timeline.ToolFailed:
		if t.Interrupted {
			return "interrupted"
		}
		return "failed"
	case timeline.ToolBlocked:
		return "blocked"
	}
	if added, ok := t.Metadata[contract.MetaAdded]; ok {
		return "+" + added + " −" + t.Metadata[contract.MetaRemoved]
	}
	if code := t.Metadata[contract.MetaExitCode]; code != "" && code != "0" {
		return "exit " + code
	}
	if n := changedCount(t.Metadata); n > 0 {
		return fmt.Sprintf("%d changed", n)
	}
	return seconds(t.Elapsed)
}

// changedCount is how many files a command's result says it changed.
func changedCount(meta map[string]string) int {
	var files []contract.ChangedFile
	_ = json.Unmarshal([]byte(meta[contract.MetaChanged]), &files)
	more, _ := strconv.Atoi(meta[contract.MetaChangedMore])
	return len(files) + more
}

// toolOutput is what a tool call wrote or returned, as its block shows it:
// its live output while it runs, and its result after. Of a result cut for
// being too long it is the part kept.
func toolOutput(it *timeline.Item) string {
	text := it.Text
	if it.Tool.State == timeline.ToolRunning || text == "" {
		text = it.Tool.Output
	}
	if it.Tool.Spilled {
		text, _ = spillCut(text)
	}
	return strings.TrimRight(text, "\n")
}

// spillMark starts the line the runtime ends the kept part of a cut result
// with, for the model: it names the whole size, and how to read the rest.
const spillMark = "[Result cut: "

// spillCut splits a cut result into the part kept and the size of the whole,
// as the runtime writes it ("48 KiB"). A result with no such line is kept
// whole, with no size.
func spillCut(text string) (kept, size string) {
	kept, after, found := strings.CutLast(text, spillMark)
	if !found {
		return text, ""
	}
	size, _, _ = strings.Cut(after, ",")
	return kept, size
}

// toolBody builds what a tool call wrote or returned, in a block under its
// line: its live output while it runs, and its result after. A result too
// long to keep whole ends with a quiet line that says how much it was. It
// follows the call as it runs and ends.
func (a *App) toolBody(cv *conversation, it *timeline.Item) {
	if a.detail() == detailVerbose {
		a.editorBlock(cv, it)
		return
	}
	a.outputBlock(func() string {
		cv.state()
		return orDefault(toolOutput(it), "No output")
	})
	ui.Show(func() bool {
		cv.state()
		return it.Tool.Spilled
	}, func() {
		a.labelOf(func() string {
			cv.state()
			return spillNote(it.Text)
		}).Style(s.Padding(gapTight, toolPad, 0, toolPad))
	})
}

// outputBlock builds a filled block of text in the code font that follows
// what text reads, can be selected, and scrolls once it is taller than
// toolBodyMax.
func (a *App) outputBlock(text func() string) {
	ui.ScrollView().Style(s.MaxHeight(toolBodyMax), s.Radius(radiusBlock), s.Background(a.look.fill)).Children(func() {
		ui.Text(text).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCode), s.LineHeight(lineHeight), s.TextColor(a.look.text2), s.Padding(gapLoose+2, toolPad))
	})
}

// spillNote is the quiet line under a result cut for being too long: how
// much the whole result was, when it says.
func spillNote(text string) string {
	if _, size := spillCut(text); size != "" {
		return "Showing the start of " + size
	}
	return "Showing the start of the result"
}
