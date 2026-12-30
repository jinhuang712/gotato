package window

import (
	_ "embed"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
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
var chipForm = regexp.MustCompile(fmt.Sprintf("%[1]c?([%[2]s]%[3]s(%[4]s)%[3]s([0-9]+)%[5]s)%[1]c?", chipEdge,
	strings.Join(slices.Sorted(maps.Values(chipIcons)), ""), chipGlue, strings.Join(slices.Sorted(maps.Keys(chipIcons)), "|"), chipEnd))

// chip is the file as the composer's text names it.
func (f handed) chip() string {
	return string(chipEdge) + chipIcons[f.Kind()] + chipGlue + f.Kind() + chipGlue + strconv.Itoa(f.Number()) + chipEnd + string(chipEdge)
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
	for _, c := range chipsIn(h.draft.words.Get(), h.files.Get()) {
		box := ui.TextRange{Start: c.left, End: c.right, Background: colors.fill2, Radius: chipRadius, PaddingX: chipPad}
		if h.lit.Get() == c.file.Label {
			box.Background, box.Color = colors.solid, colors.onSolid
		}
		out = append(out, box)
	}
	return out
}

// bubbleText builds the words of the person's message, with a reference for each
// file and address it names.
func (h *handing) bubbleText(v *streamView, it *timeline.Item, files []handed) ui.Element {
	seen := ui.Untrack(func() known { return h.knownAt(v.cv, it) })
	labels := byLabel(files)
	type look struct {
		folder  string
		finding bool
	}
	return ui.Column().Selectable().CopyData(copyWords).Children(func() {
		ui.RichText(func() {
			ui.DynamicOn(func() look { return look{h.folderNow(seen, v.cv), v.finding()} }, func(now look) {
				seen.folder = now.folder
				refs := seen.references(it.Text)
				names := namesWithFiles(refs, files)[:len(refs)]
				if now.finding {
					names = namesInSearch(refs, it.Text, labels)
				}
				h.bubbleRuns(v, it, labels, refs, names)
			})
		}).Style(chipFont)
	})
}

// While searching, expose the path or mark the match was counted in.
func namesInSearch(refs []reference, text string, labels map[string]handed) []string {
	names := make([]string, len(refs))
	for i, r := range refs {
		name := written(text[r.start:r.end], labels)
		if chip := chipForm.FindStringSubmatch(name); chip != nil {
			name = chip[chipKind] + chipGlue + chip[chipNumber]
		}
		names[i] = name
	}
	return names
}

func (h *handing) bubbleRuns(v *streamView, it *timeline.Item, labels map[string]handed, refs []reference, names []string) {
	read := func(from, to int) string { return written(it.Text[from:to], labels) }
	words := func(from, to int) {
		if from < to {
			ui.Spans(func() []ui.Span { return foundSpans(v.spot.Get(), it.ID, read(0, from), read(from, to)) })
		}
	}
	at := 0
	for i, r := range refs {
		words(at, r.start)
		h.bubbleReference(v, it.ID, read(0, r.start), names[i], r)
		at = r.end
	}
	words(at, len(it.Text))
}

// byLabel is files by their labels.
func byLabel(files []handed) map[string]handed {
	labels := make(map[string]handed, len(files))
	for _, f := range files {
		labels[f.Label] = f
	}
	return labels
}
