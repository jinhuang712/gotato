package window

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// handed is a file the person hands over, with the key its picture is kept
// under. alone says it is the only file of a message that was sent, which
// needs no number.
type handed struct {
	contract.Attachment
	key   string
	alone bool
}

// name is the file's name, which a pasted one has none of.
func (f handed) name() string {
	name := filepath.Base(f.Path)
	if f.Path == "" || strings.HasPrefix(name, contract.PastedName) {
		return "pasted"
	}
	return name
}

// number is the number of the file's label.
func (f handed) number() string {
	_, number, _ := strings.Cut(f.Label, "#")
	return number
}

// handing is the files of the composer. The draft's text says which of them
// the next message carries: those whose mark it holds. So deleting a mark
// takes its file out, and undoing that puts it back.
type handing struct {
	// files are the files the draft may name, by label.
	files *ui.Signal[map[string]handed]
	// over says files are dragged over the window, and lit is the label of the
	// file under the pointer, whose mark shows.
	over *ui.Signal[bool]
	lit  *ui.Signal[string]
}

func newHanding() handing {
	return handing{files: ui.NewSignalFunc(map[string]handed{}, nil), over: ui.NewSignal(false), lit: ui.NewSignal("")}
}

// keyOf is the key of a file's picture: the hash of a file with no path, and
// otherwise the path with the time of its last change, so that a file saved
// again shows as it is now.
func keyOf(f contract.Attachment) string {
	if f.Path == "" {
		sum := sha256.Sum256(f.Data)
		return hex.EncodeToString(sum[:])
	}
	info, err := os.Stat(f.Path)
	if err != nil {
		return f.Path
	}
	return f.Path + "@" + info.ModTime().String()
}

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
func (a *App) handPaths(paths []string) {
	files := make([]contract.Attachment, len(paths))
	for i, path := range paths {
		files[i] = contract.Attachment{Label: kindOf(path), Path: path}
	}
	a.hand(files)
}

// hand puts the marks of files where the caret is. The Label of each file is
// its kind, and gets the next number of the conversation.
func (a *App) hand(files []contract.Attachment) {
	if len(files) == 0 || a.composer == nil {
		return
	}
	known, next := maps.Clone(a.handing.files.Peek()), a.lastNumber()
	marks := make([]string, len(files))
	for i, f := range files {
		next++
		f.Label = fmt.Sprintf("%s #%d", f.Label, next)
		known[f.Label], marks[i] = handed{Attachment: f, key: keyOf(f)}, f.Mark()
	}
	a.handing.files.Set(known)
	text := []rune(a.draft.Peek())
	start, end := a.composer.TextSelection()
	start, end = min(start, len(text)), min(end, len(text))
	put := strings.Join(marks, " ")
	if start > 0 && needsSpace(text[start-1]) && !strings.ContainsRune("([{\"'", text[start-1]) {
		put = " " + put
	}
	if end < len(text) && (unicode.IsLetter(text[end]) || unicode.IsDigit(text[end])) && needsSpace(text[end]) {
		put += " "
	}
	a.composer.ReplaceText(start, end, put)
	a.focusComposer()
}

// firstWide is the first of the scripts that are written with no space
// between words, such as Chinese.
const firstWide = 0x2E80

// needsSpace reports whether a space parts a mark from r beside it.
func needsSpace(r rune) bool { return !unicode.IsSpace(r) && r < firstWide }

// lastNumber is the highest number a file of the open conversation has: in
// its messages, its queue and the draft.
func (a *App) lastNumber() int {
	last := 0
	for _, f := range a.handing.files.Peek() {
		last = max(last, numberIn(f.Label))
	}
	if cv := ui.Untrack(a.conv); cv != nil {
		for _, f := range filesOf(cv.live.Peek()) {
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

// filesOf are the files of a conversation's messages, the queued ones among
// them.
func filesOf(state *timeline.State) []contract.Attachment {
	var out []contract.Attachment
	for _, it := range state.Items() {
		out = append(out, it.Files...)
	}
	for _, m := range state.Queue() {
		out = append(out, m.Files...)
	}
	return out
}

// adopt takes the files of an earlier message for the draft, and returns the
// message's text. A file whose label the draft gave another file gets the
// next number, in the text too.
func (a *App) adopt(text string, files []contract.Attachment) string {
	known, next := maps.Clone(a.handing.files.Peek()), a.lastNumber()
	renamed := map[string]string{}
	for _, f := range files {
		f.Note = ""
		mark, file := f.Mark(), handed{Attachment: f, key: keyOf(f)}
		if held, ok := known[f.Label]; ok && held.key != file.key {
			// [DATA-LOSS] two files under one label would send the one the person did not mean.
			next++
			kind, _, _ := strings.Cut(f.Label, " ")
			file.Label = fmt.Sprintf("%s #%d", kind, next)
			renamed[mark] = file.Mark()
		}
		known[file.Label] = file
	}
	a.handing.files.Set(known)
	return contract.AttachmentMark.ReplaceAllStringFunc(text, func(mark string) string {
		return orDefault(renamed[mark], mark)
	})
}

// markAt is a mark of a file in a text: the runes from start up to end.
type markAt struct {
	start, end int
	file       handed
}

// marksIn finds the marks in text that name one of files, in order.
func marksIn(text string, files map[string]handed) []markAt {
	var out []markAt
	for _, at := range contract.AttachmentMark.FindAllStringSubmatchIndex(text, -1) {
		f, ok := files[text[at[2]:at[3]]]
		if !ok {
			continue
		}
		start := utf8.RuneCountInString(text[:at[0]])
		out = append(out, markAt{start: start, end: start + utf8.RuneCountInString(text[at[0]:at[1]]), file: f})
	}
	return out
}

// namedIn returns the files of files that text names, each once, in order.
func namedIn(text string, files map[string]handed) []handed {
	var out []handed
	for _, m := range marksIn(text, files) {
		if !slices.ContainsFunc(out, func(f handed) bool { return f.Label == m.file.Label }) {
			out = append(out, m.file)
		}
	}
	return out
}

// carried returns the files a message of text carries.
func (a *App) carried(text string) []contract.Attachment {
	var out []contract.Attachment
	for _, f := range namedIn(text, a.handing.files.Peek()) {
		out = append(out, f.Attachment)
	}
	return out
}

// dropSent lets go of the files that neither the draft nor the one an Edit
// put aside names, once a message was taken.
func (a *App) dropSent() {
	known := a.handing.files.Peek()
	kept := map[string]handed{}
	for _, f := range namedIn(a.draft.Peek()+"\n"+a.back.Peek().kept, known) {
		kept[f.Label] = f
	}
	if len(kept) != len(known) {
		a.handing.files.Set(kept)
	}
}

// unhand takes a file out of the draft: each of its marks, with the space
// that would be left over.
func (a *App) unhand(label string) {
	for _, m := range slices.Backward(marksIn(a.draft.Peek(), a.handing.files.Peek())) {
		if m.file.Label == label {
			a.cutMark(m)
		}
	}
	a.focusComposer()
}

// cutMark deletes one mark from the draft, and one space with it when it
// stands between two, or at the start before one.
func (a *App) cutMark(m markAt) {
	text := []rune(a.draft.Peek())
	end := m.end
	if end < len(text) && text[end] == ' ' && (m.start == 0 || unicode.IsSpace(text[m.start-1])) {
		end++
	}
	a.composer.ReplaceText(m.start, end, "")
}

// markKey has the caret treat a mark as one character: an arrow passes it,
// and Backspace and Delete take it out. It reports whether it took the key.
func (a *App) markKey(k ui.TextKey) bool {
	start, end := a.composer.TextSelection()
	if start != end || (k.Mods != 0 && k.Mods != ui.Alt) {
		return false
	}
	return slices.ContainsFunc(marksIn(k.Text(), a.handing.files.Peek()), func(m markAt) bool { return a.keyAtMark(k.Key, start, m) })
}

// keyAtMark does what key does to the mark m with the caret beside it or in
// it, and reports whether it did anything.
func (a *App) keyAtMark(key ui.Key, caret int, m markAt) bool {
	before, after := m.start < caret && caret <= m.end, m.start <= caret && caret < m.end
	switch {
	case before && key == ui.KeyBackspace, after && key == ui.KeyDelete:
		a.cutMark(m)
	case before && key == ui.KeyLeft:
		a.composer.SetTextSelection(m.start, m.start)
	case after && key == ui.KeyRight:
		a.composer.SetTextSelection(m.end, m.end)
	default:
		return false
	}
	return true
}

// pasteInto returns what a paste into the composer does: it hands over the
// files copied in Finder, or an image copied with no text, and leaves any
// other paste to the composer. An app that copies text often puts a picture
// of it on the clipboard too.
func (a *App) pasteInto(clipboard ui.Clipboard) func(text string) bool {
	return func(text string) bool {
		if paths, err := clipboard.Data(transfer.FileList).Files(); err == nil && len(paths) > 0 {
			a.handPaths(paths)
			return true
		}
		if text != "" {
			return false
		}
		data, err := clipboard.Data(transfer.PNG).Read(transfer.PNG)
		if err != nil || len(data) == 0 {
			return false
		}
		a.hand([]contract.Attachment{{Label: contract.AttachedImage, Data: data}})
		return true
	}
}

// AttachFiles lets the person pick files to hand over. It is what the menu's
// Attach Files does.
func (a *App) AttachFiles() {
	if a.cfg.PickFiles == nil || a.pane() != paneBody {
		return
	}
	go func() {
		paths := a.cfg.PickFiles(a.cfg.Home)
		a.cfg.Post(func() { a.handPaths(paths) })
	}()
}
