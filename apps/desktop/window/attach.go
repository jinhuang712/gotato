package window

import (
	"maps"
	"os"
	"path/filepath"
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

// takeFiles hands over the files at paths, unless the open conversation takes no
// messages.
func (a *App) takeFiles(paths []string) {
	if !ui.Untrack(a.convs.locked) {
		a.handing.handPaths(paths)
	}
}

// hand keeps attachments in the strip. An insertion in existing words
// also leaves marks at the caret, so the sentence can refer to each file.
func (h *handing) hand(files []newFile) {
	if len(files) == 0 || h.draft.field == nil {
		return
	}
	marks := h.markFiles(files)
	if h.draft.words.Peek() == "" {
		h.draft.addToTray(marks)
		return
	}
	h.draft.insert(func(before, after []rune) string { return spaced(marks, before, after) })
	h.draft.focus()
}

// markFiles gives the files their numbers and returns their marks in order.
func (h *handing) markFiles(files []newFile) string {
	known, next := maps.Clone(h.files.Peek()), h.lastNumber()
	chips := make([]string, len(files))
	for i, f := range files {
		next++
		told := contract.Attachment{Label: contract.LabelOf(f.kind, next), Path: f.path, Data: f.data}
		file := handed{Attachment: told, key: keyOf(told)}
		known[file.Label], chips[i] = file, file.chip()
	}
	h.files.Set(known)
	return strings.Join(chips, " ")
}

func (d *draft) addToTray(marks string) {
	if head := d.tray.Peek().marks; head != "" {
		marks = head + " " + marks
	}
	d.tray.Set(attachmentTray{marks: marks})
	d.focus()
}

// addToFollowUp appends to the draft without replacing a selection. A
// second request for the same file brings its control into view.
func (a *App) addToFollowUp(f handed) {
	h := &a.handing
	// [DATA-LOSS] replacing marked text would discard the input method's candidate.
	if h.draft.composing() {
		a.problem.Set("Finish typing the current word before attaching a file.")
		return
	}
	for _, file := range namedIn(h.draft.Peek(), h.files.Peek()) {
		if file.Path != "" && filepath.Clean(file.Path) == filepath.Clean(f.Path) {
			tile := h.tiles[file.Label]
			tile.Focus()
			tile.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
			return
		}
	}
	info, err := os.Stat(f.Path)
	if err != nil {
		a.problem.Set(sentence("Could not find " + f.displayName()))
		return
	}
	// [SECURITY] a named pipe or device cannot be handed over as an ordinary file.
	if !info.Mode().IsRegular() && !info.IsDir() {
		a.problem.Set("Could not attach " + f.displayName())
		return
	}
	h.draft.addToTray(h.markFiles([]newFile{{kind: kindOf(f.Path), path: f.Path}}))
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

// needsSpace reports whether a space parts a chip from r beside it. Korean
// stands among the wide scripts and has spaces between its words.
func needsSpace(r rune) bool {
	return !isSpace(r) && (r < firstWide || unicode.Is(unicode.Hangul, r))
}

// isSpace reports whether r is a space of the text, and not the edge of a chip.
func isSpace(r rune) bool { return unicode.IsSpace(r) && r != chipEdge }

// lastNumber is the highest number a file has that the window knows of. The
// Daemon, which knows them all, numbers a file anew whose number is taken.
func (h *handing) lastNumber() int {
	last := 0
	for _, f := range h.inUse() {
		last = max(last, f.Number())
	}
	return last
}

// inUse are the files that have a label in the open conversation: in its messages,
// its queue and the draft.
func (h *handing) inUse() []contract.Attachment {
	files := attachments(slices.Collect(maps.Values(h.files.Peek())))
	if cv := ui.Untrack(h.convs.current); cv != nil {
		files = append(files, cv.files()...)
	}
	return files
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
// text as the composer holds it. A file whose label another file has gets the next
// number, in the text too.
func (h *handing) adopt(text string, files []contract.Attachment) string {
	known, named := maps.Clone(h.files.Peek()), make(map[string]handed, len(files))
	labels := contract.Renumber(files, h.inUse())
	for _, f := range files {
		before := f.Label
		f.Label, f.Note = labels[before], ""
		named[before] = handed{Attachment: f, key: keyOf(f)}
		known[f.Label] = named[before]
	}
	h.files.Set(known)
	return written(text, named)
}

// removeFromTray keeps the last removal available to Undo.
func (h *handing) removeFromTray(label string) {
	tray := h.draft.tray.Peek()
	var kept []string
	removed := false
	for _, c := range chipsIn(tray.marks, h.files.Peek()) {
		if c.file.Label == label {
			removed = true
		} else {
			kept = append(kept, c.file.chip())
		}
	}
	if removed {
		h.draft.tray.Set(attachmentTray{marks: strings.Join(kept, " "), removed: tray.marks})
	}

}

// unhand takes a file out of the draft: each of its chips, with the space
// that would be left over. The caret stays beside the words it was at.
func (h *handing) unhand(label string) {
	h.removeFromTray(label)
	start, caret := h.draft.field.TextSelection()
	for _, c := range slices.Backward(chipsIn(h.draft.words.Peek(), h.files.Peek())) {
		if c.file.Label != label {
			continue
		}
		cut := h.cutChip(c)
		if start > c.start {
			start = max(c.start, start-cut)
		}
		if caret > c.start {
			caret = max(c.start, caret-cut)
		}
	}
	h.draft.field.SetTextSelection(start, caret)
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
	if a.cfg.PickFiles == nil || !ui.Untrack(a.talks) || ui.Untrack(a.convs.locked) {
		return
	}
	go func() {
		paths := a.cfg.PickFiles(a.cfg.Home)
		a.daemon.post(func() { a.takeFiles(paths) })
	}()
}
