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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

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
// the next message carries: those whose chip it holds. So deleting a chip
// takes its file out, and undoing that puts it back.
type handing struct {
	// files are the files the draft may name, by label.
	files *ui.Signal[map[string]handed]
	// over says files are dragged over the window, and lit is the label of the
	// file under the pointer, whose chip shows.
	over *ui.Signal[bool]
	lit  *ui.Signal[string]
	// sent are the files of the messages sent from here that do not show in
	// the conversation yet, by the message's text without the space around it.
	sent map[string][]handed
}

func newHanding() handing {
	return handing{files: ui.NewSignalFunc(map[string]handed{}, nil), over: ui.NewSignal(false), lit: ui.NewSignal(""), sent: map[string][]handed{}}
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

// hand puts the chips of files where the caret is. The Label of each file is
// its kind, and gets the next number of the conversation.
func (a *App) hand(files []contract.Attachment) {
	if len(files) == 0 || a.composer == nil {
		return
	}
	known, next := maps.Clone(a.handing.files.Peek()), a.lastNumber()
	chips := make([]string, len(files))
	for i, f := range files {
		next++
		f.Label = fmt.Sprintf("%s #%d", f.Label, next)
		file := handed{Attachment: f, key: keyOf(f)}
		known[f.Label], chips[i] = file, file.chip()
	}
	a.handing.files.Set(known)
	text := []rune(a.draft.Peek())
	start, end := a.composer.TextSelection()
	start, end = min(start, len(text)), min(end, len(text))
	put := strings.Join(chips, " ")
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

// needsSpace reports whether a space parts a chip from r beside it.
func needsSpace(r rune) bool { return !isSpace(r) && r < firstWide }

// isSpace reports whether r is a space of the text, and not the edge of a chip.
func isSpace(r rune) bool { return unicode.IsSpace(r) && r != chipEdge }

// lastNumber is the highest number a file of the open conversation has: in
// its messages, its queue and the draft.
func (a *App) lastNumber() int {
	last := 0
	for _, f := range a.handing.files.Peek() {
		last = max(last, numberIn(f.Label))
	}
	if cv := ui.Untrack(a.conv); cv != nil {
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
func (a *App) adopt(text string, files []contract.Attachment) string {
	known, next := maps.Clone(a.handing.files.Peek()), a.lastNumber()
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
	a.handing.files.Set(known)
	return written(text, named)
}

// namedIn returns the files of files that text names, each once, in order.
func namedIn(text string, files map[string]handed) []handed {
	var out []handed
	for _, c := range chipsIn(text, files) {
		if !slices.ContainsFunc(out, func(f handed) bool { return f.Label == c.file.Label }) {
			out = append(out, c.file)
		}
	}
	return out
}

// carried returns the files that the composer's text names.
func (a *App) carried(text string) []contract.Attachment {
	var out []contract.Attachment
	for _, f := range namedIn(text, a.handing.files.Peek()) {
		out = append(out, f.Attachment)
	}
	return out
}

// arrival is how a message comes into the conversation: one with files that
// was just sent from here fades in, as its files leave the composer, and any
// other is there. A pasted image, which has a path only once it was sent,
// keeps the picture it had.
func (a *App) arrival(text string, files []handed) s.Attr {
	text = strings.TrimSpace(text)
	before, ok := a.handing.sent[text]
	if !ok {
		return s.Attr{}
	}
	delete(a.handing.sent, text)
	for i, f := range files {
		if i < len(before) {
			a.thumbs.rename(before[i].key, f.key)
		}
	}
	shown := ui.NewAnimated(0, fadeMotion)
	shown.Set(1)
	return ui.LiveOpacity(shown)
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

// unhand takes a file out of the draft: each of its chips, with the space
// that would be left over. The caret stays beside the words it was at.
func (a *App) unhand(label string) {
	_, caret := a.composer.TextSelection()
	for _, c := range slices.Backward(chipsIn(a.draft.Peek(), a.handing.files.Peek())) {
		if c.file.Label != label {
			continue
		}
		if cut := a.cutChip(c); caret > c.start {
			caret = max(c.start, caret-cut)
		}
	}
	a.composer.SetTextSelection(caret, caret)
	a.focusComposer()
}

// cutChip deletes one chip from the draft, and one space with it when it
// stands between two, or at the start before one. It returns how many runes
// it deleted.
func (a *App) cutChip(c chipAt) int {
	text := []rune(a.draft.Peek())
	end := c.end
	if end < len(text) && text[end] == ' ' && (c.start == 0 || isSpace(text[c.start-1])) {
		end++
	}
	a.composer.ReplaceText(c.start, end, "")
	return end - c.start
}

// chipKey has the caret treat a chip as one character: an arrow passes it,
// and Backspace and Delete take it out. It reports whether it took the key.
func (a *App) chipKey(k ui.TextKey) bool {
	switch k.Key {
	case ui.KeyBackspace, ui.KeyDelete, ui.KeyLeft, ui.KeyRight:
	default:
		return false
	}
	start, end := a.composer.TextSelection()
	if start != end || (k.Mods != 0 && k.Mods != ui.Alt) {
		return false
	}
	return slices.ContainsFunc(chipsIn(k.Text(), a.handing.files.Peek()), func(c chipAt) bool { return a.keyAtChip(k.Key, start, c) })
}

// keyAtChip does what key does to the chip c with the caret beside it or in
// it, and reports whether it did anything.
func (a *App) keyAtChip(key ui.Key, caret int, c chipAt) bool {
	before, after := c.start < caret && caret <= c.end, c.start <= caret && caret < c.end
	switch {
	case before && key == ui.KeyBackspace, after && key == ui.KeyDelete:
		a.cutChip(c)
	case before && key == ui.KeyLeft:
		a.composer.SetTextSelection(c.start, c.start)
	case after && key == ui.KeyRight:
		a.composer.SetTextSelection(c.end, c.end)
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
