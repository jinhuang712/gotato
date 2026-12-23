package window

import (
	_ "embed"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A chip is the mark of a file as the window shows it: an icon and a name,
// such as "Image 1", where the message says "[Image #1]". It is text, so it
// wraps, is selected and is undone with the words around it. The composer
// holds chips, and a message marks: written turns marks into chips, and said
// turns chips into marks.

// chipIcons are the characters that marks.ttf draws as the icon of each kind
// of file.
var chipIcons = map[string]string{
	contract.AttachedImage:  "\U0001F5BB",
	contract.AttachedFile:   "\U0001F5CE",
	contract.AttachedFolder: "\U0001F5C0",
}

const (
	// chipGlue is a space that no line breaks at.
	chipGlue = "\u00a0"
	// chipEnd ends a chip with nothing to see, so that a digit typed after
	// "Image 1" does not make it "Image 12".
	chipEnd = "\u200c"
	// chipEdge is a hair of room between the box of a chip and what stands
	// beside it, such as a Chinese word, which no space parts from it.
	chipEdge = '\u200a'
)

// The groups of chipForm by their number, which said writes as $2 and $3: the
// whole chip, what the box holds, the kind and the number.
const (
	chipWhole = iota
	chipBox
	chipKind
	chipNumber
)

// chipForm finds the chips in a text. Its groups are what the box holds, the
// kind and the number. A chip the person selected and pasted may have lost an
// edge.
var chipForm = regexp.MustCompile(string(chipEdge) + "?([\U0001F5BB\U0001F5CE\U0001F5C0]" + chipGlue +
	"(" + contract.AttachedImage + "|" + contract.AttachedFile + "|" + contract.AttachedFolder + ")" + chipGlue + "([0-9]+)" + chipEnd + ")" + string(chipEdge) + "?")

// chip is the file as the composer's text names it.
func (f handed) chip() string {
	kind, _, _ := strings.Cut(f.Label, " ")
	return string(chipEdge) + chipIcons[kind] + chipGlue + kind + chipGlue + f.number() + chipEnd + string(chipEdge)
}

// written returns a message's text with a chip for each mark that names one
// of files, by the label the message gives it.
func written(text string, files map[string]handed) string {
	for label, f := range files {
		text = strings.ReplaceAll(text, "["+label+"]", f.chip())
	}
	return text
}

// said returns the composer's text as a message says it.
func said(text string) string { return chipForm.ReplaceAllString(text, "[$2 #$3]") }

// chipAt is the chip of a file in a text: the runes from start up to end, and
// of them the box, from left up to right.
type chipAt struct {
	start, end, left, right int
	file                    handed
}

// chipsIn finds the chips in text that name one of files, in order.
func chipsIn(text string, files map[string]handed) []chipAt {
	var out []chipAt
	for _, at := range chipForm.FindAllStringSubmatchIndex(text, -1) {
		// The bytes of a group go from at[2*group] up to at[2*group+1].
		words := func(group int) string { return text[at[2*group]:at[2*group+1]] }
		f, ok := files[words(chipKind)+" #"+words(chipNumber)]
		if !ok {
			continue
		}
		runes := func(group int) (from, to int) {
			return utf8.RuneCountInString(text[:at[2*group]]), utf8.RuneCountInString(text[:at[2*group+1]])
		}
		c := chipAt{file: f}
		c.start, c.end = runes(chipWhole)
		c.left, c.right = runes(chipBox)
		out = append(out, c)
	}
	return out
}

// marksFont holds the icons of the chips. scripts/desktop-marks.py builds it.
//
//go:embed marks.ttf
var marksFont []byte

// addMarksFont lets a text use marksFont.
var addMarksFont = sync.OnceValue(func() error { return ui.RegisterFont(marksFont, "Gotato Marks") })

// chipFont sets a text that holds chips: the system's font, and marksFont for
// the icons it lacks.
var chipFont = s.Font("system-ui, Gotato Marks")

// chipRadius and chipPad shape the box of a chip.
const (
	chipRadius = 6
	chipPad    = 5
)

// draftChips are the looks of the chips in the composer: a filled box each,
// and the solid one for the file under the pointer.
func (h *handing) draftChips() []ui.TextRange {
	var out []ui.TextRange
	for _, c := range chipsIn(h.draft.Get(), h.files.Get()) {
		box := ui.TextRange{Start: c.left, End: c.right, Background: h.look.fill2, Radius: chipRadius, PaddingX: chipPad}
		if h.lit.Get() == c.file.Label {
			box.Background, box.Color = h.look.solid, h.look.onSolid
		}
		out = append(out, box)
	}
	return out
}

// onlyMarks reports whether a message says nothing but the marks of files.
func onlyMarks(text string) bool {
	return strings.TrimSpace(contract.AttachmentMark.ReplaceAllString(text, "")) == ""
}

// bubbleText builds the words of the person's message. The chip of one of its
// files opens the file.
func (h *handing) bubbleText(v *streamView, it *timeline.Item, files []handed) ui.Element {
	if len(files) == 0 {
		return ui.Spans(func() []ui.Span { return h.foundSpans(v.spot.Get(), it.ID, "", it.Text) }).Selectable()
	}
	labels := byLabel(files)
	text := written(it.Text, labels)
	runes := []rune(text)
	words := func(from, to int) {
		ui.Spans(func() []ui.Span {
			return h.foundSpans(v.spot.Get(), it.ID, string(runes[:from]), string(runes[from:to]))
		})
	}
	return ui.RichText(func() {
		at := 0
		for _, c := range chipsIn(text, labels) {
			words(at, c.left)
			ui.Text(string(runes[c.left:c.right])).Style(s.Background(h.look.fill2), s.Radius(chipRadius), s.Padding(1, chipPad), s.TextColor(h.look.text)).
				OnClick(func() { h.opener.openFile(c.file.Path) })
			at = c.right
		}
		words(at, len(runes))
	}).Style(chipFont).Selectable()
}

// byLabel is files by their labels.
func byLabel(files []handed) map[string]handed {
	labels := make(map[string]handed, len(files))
	for _, f := range files {
		labels[f.Label] = f
	}
	return labels
}
