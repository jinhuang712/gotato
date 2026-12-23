package window

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// imageEndings are the endings of the files that are handed over as images.
var imageEndings = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".tiff", ".tif", ".bmp"}

// kindOf is the kind of the file at path, as its label names it.
func kindOf(path string) string {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return contract.AttachedFolder
	}
	if slices.Contains(imageEndings, strings.ToLower(filepath.Ext(path))) {
		return contract.AttachedImage
	}
	return contract.AttachedFile
}

// handPaths hands over the files at paths.
func (h *handing) handPaths(paths []string) {
	files := make([]contract.Attachment, len(paths))
	for i, path := range paths {
		files[i] = contract.Attachment{Label: kindOf(path), Path: path}
	}
	h.hand(files)
}

// hand puts the chips of files where the caret is. The Label of each file is
// its kind, and gets the next number of the conversation.
func (h *handing) hand(files []contract.Attachment) {
	if len(files) == 0 || h.a.composer == nil {
		return
	}
	known, next := maps.Clone(h.files.Peek()), h.lastNumber()
	chips := make([]string, len(files))
	for i, f := range files {
		next++
		f.Label = fmt.Sprintf("%s #%d", f.Label, next)
		file := handed{Attachment: f, key: keyOf(f)}
		known[f.Label], chips[i] = file, file.chip()
	}
	h.files.Set(known)
	text := []rune(h.a.draft.Peek())
	start, end := h.a.composer.TextSelection()
	start, end = min(start, len(text)), min(end, len(text))
	h.a.composer.ReplaceText(start, end, spaced(strings.Join(chips, " "), text[:start], text[end:]))
	h.a.focusComposer()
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

// needsSpace reports whether a space parts a chip from r beside it.
func needsSpace(r rune) bool { return !isSpace(r) && r < firstWide }

// isSpace reports whether r is a space of the text, and not the edge of a chip.
func isSpace(r rune) bool { return unicode.IsSpace(r) && r != chipEdge }

// lastNumber is the highest number a file of the open conversation has: in
// its messages, its queue and the draft.
func (h *handing) lastNumber() int {
	last := 0
	for _, f := range h.files.Peek() {
		last = max(last, numberIn(f.Label))
	}
	if cv := ui.Untrack(h.a.convs.current); cv != nil {
		for _, f := range cv.files() {
			last = max(last, numberIn(f.Label))
		}
	}
	return last
}

// numberIn is the number of a file's label, or 0 for one with none.
func numberIn(label string) int {
	_, number, _ := strings.Cut(label, "#")
	n, _ := strconv.Atoi(number)
	return n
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
	known, next := maps.Clone(h.files.Peek()), h.lastNumber()
	named := map[string]handed{}
	for _, f := range files {
		f.Note = ""
		file := handed{Attachment: f, key: keyOf(f)}
		if held, ok := known[f.Label]; ok && held.key != file.key {
			// [DATA-LOSS] two files under one label would send the one the person did not mean.
			next++
			kind, _, _ := strings.Cut(f.Label, " ")
			file.Label = fmt.Sprintf("%s #%d", kind, next)
		}
		known[file.Label], named[f.Label] = file, file
	}
	h.files.Set(known)
	return written(text, named)
}

// unhand takes a file out of the draft: each of its chips, with the space
// that would be left over. The caret stays beside the words it was at.
func (h *handing) unhand(label string) {
	_, caret := h.a.composer.TextSelection()
	for _, c := range slices.Backward(chipsIn(h.a.draft.Peek(), h.files.Peek())) {
		if c.file.Label != label {
			continue
		}
		if cut := h.cutChip(c); caret > c.start {
			caret = max(c.start, caret-cut)
		}
	}
	h.a.composer.SetTextSelection(caret, caret)
	h.a.focusComposer()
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
		h.hand([]contract.Attachment{{Label: contract.AttachedImage, Data: data}})
		return true
	}
}

// AttachFiles lets the person pick files to hand over. It is what the menu's
// Attach Files does.
func (a *App) AttachFiles() { a.handing.pickFiles() }

// pickFiles asks the person for files while the conversation shows, and hands
// over those they pick.
func (h *handing) pickFiles() {
	if h.a.cfg.PickFiles == nil || h.a.panes.shown() != paneBody {
		return
	}
	go func() {
		paths := h.a.cfg.PickFiles(h.a.cfg.Home)
		h.a.daemon.post(func() { h.handPaths(paths) })
	}()
}
