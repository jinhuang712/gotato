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
	"github.com/jinhuang712/gotato/models"
)

// handed is a file the person hands over, with the key its picture is kept
// under. alone says it is the only file of a message that was sent, which
// needs no number. shownName distinguishes namesakes in a sent message.
type handed struct {
	contract.Attachment

	key       string
	alone     bool
	shownName string
}

// name is the file's name, which a pasted one has none of.
func (f handed) name() string {
	name := filepath.Base(f.Path)
	if f.Path == "" || strings.HasPrefix(name, contract.PastedPrefix) {
		return "pasted"
	}
	return name
}

// handing is the files of the composer. The draft's text says which of them
// the next message carries: those whose chip it holds. So deleting a chip
// takes its file out, and undoing that puts it back.
type handing struct {
	draft  *draft
	convs  *conversations
	thumbs *thumbs
	opener *opener
	// home is the person's home directory, which a tip writes as "~".
	home string

	// files are the files the draft may name, by label.
	files *ui.Signal[map[string]handed]
	// over says files are dragged over the window, and lit is the label of the
	// file under the pointer, whose chip shows.
	over *ui.Signal[bool]
	lit  *ui.Signal[string]
	// sent are the files of the messages sent from here that do not show in
	// the conversation yet, kept in FIFO order with request and session scope.
	sent []sentEntry
	// regained is the text at the top of the draft that came back unsent, as
	// far as the draft still starts with it.
	regained string

	// tiles holds the visible controls so an existing file can be located.
	tiles map[string]ui.Element
	// previewFile shows a file at some of its lines, or at its start for none, and
	// addFile puts it into the draft. Either is nil where the window has no way to do it.
	previewFile func(f handed, lines lineRange)
	addFile     func(f handed)
	// viewComments shows the comments of the draft on their lines.
	viewComments func()
}

const maxSentEntries = 64

type sentEntry struct {
	request string
	message models.MessageID
	session string
	text    string
	files   []handed
}

func newHanding(d *draft, convs *conversations, th *thumbs, o *opener) handing {
	return handing{
		draft: d, convs: convs, thumbs: th, opener: o,
		files: ui.NewSignalFunc(map[string]handed{}, nil), over: ui.NewSignal(false), lit: ui.NewSignal(""),
	}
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

// tileKey tells a file from one that has its label in another conversation.
func (f handed) tileKey() string { return f.Label + ":" + f.key }

// sameFiles reports whether a and b show the same files in the same order.
func sameFiles(a, b []handed) bool {
	return slices.EqualFunc(a, b, func(f, g handed) bool { return f.Label == g.Label && f.key == g.key })
}

// namesWithFiles names the inline references followed by the attachments.
// A file above the sentence may have a namesake inside it.
func namesWithFiles(refs []reference, files []handed) []string {
	refs = slices.Grow(refs, len(files))
	for _, f := range files {
		refs = append(refs, reference{file: f})
	}
	return shownNames(refs)
}

func tileNames(files []handed) map[string]string {
	names := make(map[string]string, len(files))
	for i, name := range namesWithFiles(nil, files) {
		names[files[i].tileKey()] = name
	}
	return names
}

// attachments are files as a message carries them.
func attachments(files []handed) []contract.Attachment {
	var out []contract.Attachment
	for _, f := range files {
		out = append(out, f.Attachment)
	}
	return out
}

// sentKey is a message's text without the space around it and the labels of its
// files, which the Daemon may number anew.
func sentKey(text string) string {
	return strings.TrimSpace(contract.AttachmentMark.ReplaceAllString(text, "[]"))
}

// recordSent queues handed files for a submitted message scoped to request and session.
func (h *handing) recordSent(request, session, text string, files []handed) {
	h.sent = append(h.sent, sentEntry{request: request, session: session, text: sentKey(text), files: files})
	if len(h.sent) > maxSentEntries {
		h.sent = h.sent[len(h.sent)-maxSentEntries:]
	}
}

// assignSession binds pending new-conversation attachment entries to the created session.
func (h *handing) assignSession(requests []string, session string) {
	if session == "" || len(requests) == 0 {
		return
	}
	for i := range h.sent {
		if h.sent[i].session == "" && slices.Contains(requests, h.sent[i].request) {
			h.sent[i].session = session
		}
	}
}

// bindMessage links a pending request to its queued MessageID so out-of-order
// commits, withdrawals, and drops target the exact submission.
func (h *handing) bindMessage(request string, message models.MessageID) {
	if request == "" || message == "" {
		return
	}
	for i := range h.sent {
		if h.sent[i].request == request {
			h.sent[i].message = message
			return
		}
	}
}

// discardSentByRequest removes the pending attachment entry for a refused or dismissed request.
func (h *handing) discardSentByRequest(request string) {
	if request == "" {
		return
	}
	h.sent = slices.DeleteFunc(h.sent, func(e sentEntry) bool { return e.request == request })
}

// discardSentByMessage removes the pending attachment entry for a withdrawn or dropped message.
func (h *handing) discardSentByMessage(message models.MessageID) {
	if message == "" {
		return
	}
	h.sent = slices.DeleteFunc(h.sent, func(e sentEntry) bool { return e.message == message })
}

// discardSession drops any pending attachment entries belonging to a deleted session.
func (h *handing) discardSession(session string) {
	if session == "" {
		return
	}
	h.sent = slices.DeleteFunc(h.sent, func(e sentEntry) bool { return e.session == session })
}

func (h *handing) popSent(session string, message models.MessageID, text string) ([]handed, bool) {
	if message != "" {
		if at := slices.IndexFunc(h.sent, func(e sentEntry) bool { return e.message == message }); at >= 0 {
			files := h.sent[at].files
			h.sent = slices.Delete(h.sent, at, at+1)
			return files, true
		}
	}
	norm := sentKey(text)
	at := slices.IndexFunc(h.sent, func(e sentEntry) bool { return e.message == "" && e.session == session && e.text == norm })
	if at < 0 {
		return nil, false
	}
	files := h.sent[at].files
	h.sent = slices.Delete(h.sent, at, at+1)
	return files, true
}

// claimThumbs matches an arriving message to its pending attachment entry and
// transfers any cached draft thumbnails to the saved attachment keys.
func (h *handing) claimThumbs(session string, message models.MessageID, text string, files []handed) bool {
	before, ok := h.popSent(session, message, text)
	if !ok {
		return false
	}
	for i, f := range files {
		if i < len(before) {
			h.thumbs.rename(before[i].key, f.key)
		}
	}
	return true
}

// arrival is how a message comes into the conversation: one with files that
// was just sent from here fades in, as its files leave the composer, and any
// other is there. A pasted image, which has a path only once it was sent,
// keeps the picture it had.
func (h *handing) arrival(session string, message models.MessageID, text string, files []handed) s.Attr {
	if !h.claimThumbs(session, message, text, files) {
		return s.Attr{}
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
