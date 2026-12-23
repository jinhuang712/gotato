package window

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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
	if f.Path == "" || strings.HasPrefix(name, contract.PastedPrefix) {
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
	kit

	draft  *draft
	convs  *conversations
	thumbs *thumbs
	opener *opener

	// files are the files the draft may name, by label.
	files *ui.Signal[map[string]handed]
	// over says files are dragged over the window, and lit is the label of the
	// file under the pointer, whose chip shows.
	over *ui.Signal[bool]
	lit  *ui.Signal[string]
	// sent are the files of the messages sent from here that do not show in
	// the conversation yet, by the message's text without the space around it.
	sent map[string][]handed
	// regained is the text at the top of the draft that came back unsent, as
	// far as the draft still starts with it.
	regained string
}

func newHanding(k kit, d *draft, convs *conversations, th *thumbs, o *opener) handing {
	return handing{kit: k, draft: d, convs: convs, thumbs: th, opener: o, files: ui.NewSignalFunc(map[string]handed{}, nil), over: ui.NewSignal(false), lit: ui.NewSignal(""), sent: map[string][]handed{}}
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
func (h *handing) carried(text string) []contract.Attachment {
	var out []contract.Attachment
	for _, f := range namedIn(text, h.files.Peek()) {
		out = append(out, f.Attachment)
	}
	return out
}

// arrival is how a message comes into the conversation: one with files that
// was just sent from here fades in, as its files leave the composer, and any
// other is there. A pasted image, which has a path only once it was sent,
// keeps the picture it had.
func (h *handing) arrival(text string, files []handed) s.Attr {
	text = strings.TrimSpace(text)
	before, ok := h.sent[text]
	if !ok {
		return s.Attr{}
	}
	delete(h.sent, text)
	for i, f := range files {
		if i < len(before) {
			h.thumbs.rename(before[i].key, f.key)
		}
	}
	shown := ui.NewAnimated(0, fadeMotion)
	shown.Set(1)
	return ui.LiveOpacity(shown)
}

// dropSent lets go of the files that neither the draft nor the one an Edit
// put aside names, once a message was taken.
func (h *handing) dropSent() {
	known := h.files.Peek()
	kept := map[string]handed{}
	for _, f := range namedIn(h.draft.Peek()+"\n"+h.draft.back.Peek().kept, known) {
		kept[f.Label] = f
	}
	if len(kept) != len(known) {
		h.files.Set(kept)
	}
}
