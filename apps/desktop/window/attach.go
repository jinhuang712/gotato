package window

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// kindOf is the kind of the file at path, as its label names it.
func kindOf(path string) string {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return contract.AttachedFolder
	}
	if contract.IsImage(path) {
		return contract.AttachedImage
	}
	return contract.AttachedFile
}

// newFile is a file that is about to be handed over and has no number yet: its
// kind, and its path or, for one with none, what it holds.
type newFile struct {
	kind, path string
	data       []byte
}

// handPaths hands over the files at paths.
func (h *handing) handPaths(paths []string) {
	files := make([]newFile, len(paths))
	for i, path := range paths {
		files[i] = newFile{kind: kindOf(path), path: path}
	}
	h.hand(files)
}

// hand puts the chips of files where the caret is, each with the next number of
// the conversation.
func (h *handing) hand(files []newFile) {
	if len(files) == 0 || h.draft.field == nil {
		return
	}
	known, next := maps.Clone(h.files.Peek()), h.lastNumber()
	chips := make([]string, len(files))
	for i, f := range files {
		next++
		told := contract.Attachment{Label: contract.LabelOf(f.kind, next), Path: f.path, Data: f.data}
		file := handed{Attachment: told, key: keyOf(told)}
		known[file.Label], chips[i] = file, file.chip()
	}
	h.files.Set(known)
	h.draft.insert(func(before, after []rune) string { return spaced(strings.Join(chips, " "), before, after) })
	h.draft.focus()
}

// spaced is chips with the spaces that part them from the text before and
// after them.
func spaced(chips string, before, after []rune) string {
	if n := len(before); n > 0 && needsSpace(before[n-1]) && !strings.ContainsRune("([{\"'", before[n-1]) {
		chips = " " + chips
	}
	if len(after) > 0 && (unicode.IsLetter(after[0]) || unicode.IsDigit(after[0])) && needsSpace(after[0]) {
		chips += " "
	}
	return chips
}

// firstWide is the first of the scripts that are written with no space
// between words, such as Chinese.
const firstWide = 0x2E80

// needsSpace reports whether a space parts a chip from r beside it. Korean stands
// among the wide scripts and has spaces between its words.
func needsSpace(r rune) bool {
	return !isSpace(r) && (r < firstWide || unicode.Is(unicode.Hangul, r))
}

// isSpace reports whether r is a space of the text, and not the edge of a chip.
func isSpace(r rune) bool { return unicode.IsSpace(r) && r != chipEdge }

// lastNumber is the highest number a file of the open conversation has: in
// its messages, its queue and the draft.
func (h *handing) lastNumber() int {
	last := 0
	for _, f := range h.files.Peek() {
		last = max(last, f.Number())
	}
	if cv := ui.Untrack(h.convs.current); cv != nil {
		for _, f := range cv.files() {
			last = max(last, f.Number())
		}
	}
	return last
}

// files are the files of the messages the conversation shows, the queued ones
// among them.
func (cv *conversation) files() []contract.Attachment {
	var out []contract.Attachment
	for _, it := range ui.Untrack(cv.shown).Items {
		out = append(out, it.Files...)
	}
	for _, m := range cv.live.Peek().Queue() {
		out = append(out, m.Files...)
	}
	return out
}

// adopt takes the files of a message for the draft, and returns the message's
// text as the composer holds it. A file whose label the draft gave another
// file gets the next number, in the text too.
func (h *handing) adopt(text string, files []contract.Attachment) string {
	known, coming := maps.Clone(h.files.Peek()), make([]handed, len(files))
	for i, f := range files {
		f.Note = ""
		coming[i] = handed{Attachment: f, key: keyOf(f)}
	}
	var held []contract.Attachment
	for _, f := range known {
		held = append(held, f.Attachment)
	}
	named := renumbered(coming, held, h.lastNumber())
	for _, f := range named {
		known[f.Label] = f
	}
	h.files.Set(known)
	return written(text, named)
}

// addressed is the composer's text as a message of the open conversation says it,
// with the files it carries. A file got its number where it was handed over, and
// the draft goes with the person from there, so one whose label the conversation
// gave another file gets the next number, in the text too.
func (h *handing) addressed(text string) (words string, files []handed) {
	var held []contract.Attachment
	if cv := ui.Untrack(h.convs.current); cv != nil {
		held = cv.files()
	}
	files = namedIn(text, h.files.Peek())
	named := renumbered(files, held, h.lastNumber())
	for i, f := range files {
		files[i] = named[f.Label]
	}
	return said(written(said(text), named)), files
}

// renumbered is files by the labels they had, where one whose label another file
// of held has gets the next number after last.
func renumbered(files []handed, held []contract.Attachment, last int) map[string]handed {
	named := make(map[string]handed, len(files))
	for _, f := range files {
		label := f.Label
		// [DATA-LOSS] two files under one label would send the one the person did not mean.
		if slices.ContainsFunc(held, func(other contract.Attachment) bool { return other.Label == label && !sameFile(f.Attachment, other) }) {
			last++
			f.Label = contract.LabelOf(f.Kind(), last)
		}
		named[label] = f
	}
	return named
}

// sameFile reports whether two attachments are one file: by the path, or by what
// they hold when neither has one.
func sameFile(x, y contract.Attachment) bool {
	return x.Path == y.Path && (x.Path != "" || bytes.Equal(x.Data, y.Data))
}

// unhand takes a file out of the draft: each of its chips, with the space
// that would be left over. The caret stays beside the words it was at.
func (h *handing) unhand(label string) {
	_, caret := h.draft.field.TextSelection()
	for _, c := range slices.Backward(chipsIn(h.draft.Peek(), h.files.Peek())) {
		if c.file.Label != label {
			continue
		}
		if cut := h.cutChip(c); caret > c.start {
			caret = max(c.start, caret-cut)
		}
	}
	h.draft.field.SetTextSelection(caret, caret)
	h.draft.focus()
}

// pasteInto returns what a paste into the composer does: it hands over the
// files copied in Finder, or an image copied with no text, and leaves any
// other paste to the composer. An app that copies text often puts a picture
// of it on the clipboard too.
func (h *handing) pasteInto(clipboard ui.Clipboard) func(text string) bool {
	return func(text string) bool {
		if paths, err := clipboard.Data(transfer.FileList).Files(); err == nil && len(paths) > 0 {
			h.handPaths(paths)
			return true
		}
		if text != "" {
			return false
		}
		data, err := clipboard.Data(transfer.PNG).Read(transfer.PNG)
		if err != nil || len(data) == 0 {
			return false
		}
		h.hand([]newFile{{kind: contract.AttachedImage, data: data}})
		return true
	}
}

// AttachFiles lets the person pick files to hand over, while the conversation
// shows. It is what the menu's Attach Files does.
func (a *App) AttachFiles() {
	if a.cfg.PickFiles == nil || a.panes.shown() != paneBody {
		return
	}
	go func() {
		paths := a.cfg.PickFiles(a.cfg.Home)
		a.daemon.post(func() { a.handing.handPaths(paths) })
	}()
}
