package window

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The icon of a reference in sizes of the text it stands in: its side, the room
// before it, which Chinese has no space for, and between it and the name, and how
// far it goes below the baseline, which sets it in the middle of a capital letter.
const (
	inlineIcon      = 0.95
	inlineIconLead  = 0.1
	inlineIconGap   = 0.22
	inlineIconDepth = 0.13
	// lineSize is the size of the lines after a name, as the toolkit's Markdown draws
	// small letters.
	lineSize = 0.75
)

// iconJoiner keeps the icon of a reference on the line of its name, and iconRune
// is what the toolkit's texts hold for the icon.
const (
	iconJoiner = "\u2060"
	iconRune   = "\ufffc"
)

// copyWords puts a selection on the clipboard as it reads, a line for each text of
// it: an icon is no letter, and the lines of a file are written as in a path.
func copyWords(parts []ui.SelectedText) transfer.Data {
	lines := make([]string, len(parts))
	for i, p := range parts {
		lines[i] = string([]rune(p.Text)[p.Start:p.End])
	}
	// A selection can start at the mark, which then has no name before it.
	marks := strings.NewReplacer(iconRune, "", iconJoiner, "", lineMark, "")
	return transfer.TextData(marks.Replace(pathLines(strings.Join(lines, "\n"))))
}

// finding reports whether the find field marks what a stream shows. It looks in
// the words of the source, so the references then show those. A binding that calls
// it follows the field.
func (v *streamView) finding() bool { return v.spot.Get().query != "" }

// preview shows a file of a message at the lines it names.
func (h *handing) preview(f handed, lines lineRange) {
	if h.previewFile != nil {
		h.previewFile(f, lines)
	}
}

// openReference opens what a reference names: a file in the window, an address in
// the browser.
func (h *handing) openReference(c *ui.Context, r reference) {
	if r.url == "" {
		h.preview(r.file, r.lines)
		return
	}
	// [SECURITY] a message names any address, and the system runs programs for some.
	if ui.SafeToOpen(r.url) {
		c.OpenURL(r.url)
	}
}

// referenceMenu fills the menu of a reference, which the system shows as it does
// that of any text. One of a reply offers its file for the next message.
func (h *handing) referenceMenu(c *ui.Context, m *ui.Menu, r reference, role timeline.ItemKind) {
	if r.url != "" {
		m.Item("Open in browser").OnClick(func() { h.openReference(c, r) })
		m.Item("Copy link").OnClick(func() { c.WriteClipboard(r.url) })
		return
	}
	if role == timeline.ItemReply && h.addFile != nil {
		m.Item("Add to follow-up").OnClick(func() { h.addFile(r.file) })
	}
	m.Item("Copy path").OnClick(func() { c.WriteClipboard(r.file.Path) })
	if h.opener.reveal != nil {
		m.Item(revealLabel).OnClick(func() { h.opener.reveal(r.file.Path) })
	}
}

// bubbleReference builds a reference in the person's message, named name. before
// is what the find field reads over it.
func (h *handing) bubbleReference(v *streamView, id, before, name string, r reference) {
	c := ui.Current()
	size := s.Dynamic(func() s.Attr {
		em := h.opener.popups.prefs.bodySize()
		return s.Of(s.Width(inlineIcon*em), s.Height(inlineIcon*em), s.BaselineShift(-inlineIconDepth*em), s.Margin(0, inlineIconGap*em, 0, inlineIconLead*em))
	})
	press := func() { h.openReference(c, r) }
	menu := func(m *ui.Menu) { h.referenceMenu(c, m, r, timeline.ItemUser) }
	ui.Icon(r.icon()).AccessHidden(true).
		Style(size, s.TextColor(referenceInk), s.Hover(s.TextColor(referenceInkOver)), s.Cursor(s.CursorPointer)).
		OnClick(press).ContextMenu(menu)
	ui.Text(iconJoiner)
	ui.Spans(func() []ui.Span {
		if file, lines := partLines(name); lines != "" {
			small := s.FontSize(lineSize * h.opener.popups.prefs.bodySize())
			return []ui.Span{{Text: file}, {Text: lines, Style: s.Of(small)}}
		}
		return foundSpans(v.spot.Get(), id, before, name)
	}).
		Style(s.TextColor(referenceInk), s.Hover(s.Underline(false), s.TextColor(referenceInkOver))).
		OnClick(press).ContextMenu(menu).Tooltip(r.place(h.home))
}

// replyReferences are the references of a reply, which the toolkit draws as links
// of its Markdown. Its source is written anew for that, block by block as the
// reply streams: a reference in prose becomes a link to its file.
type replyReferences struct {
	h     *handing
	c     *ui.Context
	cv    *conversation
	known known

	doc  *parser.Document
	scan scan
	// settled is where the last block of the source starts, and before how many
	// references stand over it: they stay as more of the reply comes.
	settled, before int
	// finding and out are the last answer of source.
	finding bool
	out     string
	// over is where the link goes whose tooltip shows.
	over *ui.Signal[string]
}

func (h *handing) replyReferences(cv *conversation, it *timeline.Item) *replyReferences {
	return &replyReferences{
		h: h, c: ui.Current(), cv: cv, known: ui.Untrack(func() known { return h.knownAt(cv, it) }),
		over: ui.NewSignal("").OwnedWrite(),
	}
}

type referenceMode struct {
	live, finding bool
}

// source is text, the Markdown of the reply, with a link for each reference. live
// says that more of it is to come. A binding that calls it follows the folder of
// the conversation.
func (r *replyReferences) source(text string, mode referenceMode) string {
	live, finding := mode.live, mode.finding
	folder := r.h.folderNow(r.known, r.cv)
	same := r.doc != nil && folder == r.known.folder && live == r.scan.live
	if same && text == r.scan.src && finding == r.finding {
		return r.out
	}
	if !same || !strings.HasPrefix(text, r.scan.src) {
		r.known.folder, r.settled, r.before = folder, 0, 0
		r.known.there = map[string]bool{}
		r.doc = parser.New(parser.Default)
	}
	r.scan = scan{known: r.known, src: text, live: live, refs: r.scan.refs[:r.before]}
	r.doc.SetStreaming(live)
	r.doc.Set(text)
	from := r.settled
	for i := 1; i < r.doc.Len(); i++ {
		b := r.doc.Block(i)
		if b.Start < from {
			continue
		}
		if b.Parent == 0 {
			r.settled, r.before = b.Start, len(r.scan.refs)
		}
		r.scan.block(r.doc, i)
	}
	r.finding, r.out = finding, r.scan.markdown(mode)
	return r.out
}

// markdown is the source of a scan with a Markdown link for each reference, and the
// pictures under the prose that names them. Images that follow each other become
// one paragraph, which shows them side by side.
func (sc *scan) markdown(mode referenceMode) string {
	if len(sc.refs) == 0 {
		return sc.src
	}
	names := shownNames(sc.refs)
	w := referenceWriter{src: sc.src, home: sc.home}
	for i, r := range sc.refs {
		if r.start >= w.underAt {
			w.flush()
		}
		if r.url != "" && r.label != "" && !r.picture {
			continue
		}
		name := names[i]
		if mode.finding && r.words != "" {
			name = r.words
		}
		w.write(r, name)
	}
	w.flush()
	w.out.WriteString(sc.src[w.at:])
	return w.out.String()
}

// referenceWriter leaves the original prose intact between references.
// Pictures mentioned within a paragraph follow it as a group.
type referenceWriter struct {
	src, home          string
	out                strings.Builder
	at, alone, underAt int
	under              []string
}

func (w *referenceWriter) write(r reference, name string) {
	gap := w.src[w.at:r.start]
	if r.alone > 0 && w.alone > 0 && strings.TrimSpace(gap) == "" {
		gap = "\n"
	}
	omit := r.under > 0 && !r.nested && r.label == "" && w.imageLine(r)
	if omit {
		gap = beforePicture(gap)
	}
	w.out.WriteString(gap)
	w.at, w.alone = r.end, r.alone
	if r.alone > 0 {
		w.out.WriteString("![" + r.label + "](<" + r.dest() + ">)")
		return
	}
	if !omit {
		w.out.WriteString(r.link(name, w.home))
	}
	if r.under > 0 {
		picture := "![](<" + r.dest() + ">)"
		w.underAt = r.under
		if !slices.Contains(w.under, picture) {
			w.under = append(w.under, picture)
		}
	}
}

// A picture on its own line after a hard or soft break already opens
// the file. Keep links in prose, but don't repeat the filename above it.
func (w *referenceWriter) imageLine(r reference) bool {
	start := strings.LastIndexByte(w.src[:r.start], '\n') + 1
	after, _, _ := strings.Cut(w.src[r.end:], "\n")
	return strings.TrimSpace(w.src[start:r.start]) == "" && strings.TrimSpace(after) == ""
}

// Removing an image line also removes its preceding Markdown break.
// An odd last backslash belongs to that break, an escaped pair to the text.
func beforePicture(gap string) string {
	line, _, found := strings.CutLast(gap, "\n")
	if !found {
		return gap
	}
	line = strings.TrimSuffix(line, "\r")
	if (len(line)-len(strings.TrimRight(line, "\\")))%2 == 1 {
		return line[:len(line)-1]
	}
	return strings.TrimRight(line, " \t")
}

func (w *referenceWriter) flush() {
	if len(w.under) > 0 {
		w.out.WriteString(w.src[w.at:w.underAt] + "\n\n" + strings.Join(w.under, "\n") + "\n")
		w.at, w.under = w.underAt, nil
	}
}

// link is the Markdown of a link to r that shows name, or its label, with its place
// in the home directory home as its title.
func (r reference) link(name, home string) string {
	label, dest := r.label, r.url
	if label == "" {
		file, lines := partLines(name)
		label = escaped(file)
		if lines != "" {
			label += "<small>" + lines + "</small>"
		}
	}
	if dest == "" {
		dest = r.dest()
	}
	return "[" + label + "](<" + dest + "> \"" + escaped(r.place(home)) + "\")"
}

// escaped is text as Markdown that reads as text.
func escaped(text string) string {
	var out strings.Builder
	for _, r := range text {
		if r < 0x80 && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}

// at is the reference a link of the reply goes to, and false for a link that goes
// to neither a file nor an address.
func (r *replyReferences) at(dest string) (reference, bool) {
	if path, lines, ok := fileDest(dest); ok {
		return reference{file: r.known.handedAt(path), lines: lines}, true
	}
	return reference{url: dest}, isWeb(dest)
}

// open shows the file a link goes to. It leaves any other link to the toolkit,
// which opens an address and nothing else.
func (r *replyReferences) open(dest string) bool {
	ref, ok := r.at(dest)
	if !ok || ref.url != "" {
		return false
	}
	r.h.preview(ref.file, ref.lines)
	return true
}

func (r *replyReferences) menu(m *ui.Menu, dest string) {
	if ref, ok := r.at(dest); ok {
		r.h.referenceMenu(r.c, m, ref, timeline.ItemReply)
	}
}

// ink is the color of a link: a link that goes nowhere looks as the text does.
//
// [LIMITATION] the Markdown of the toolkit has no style for a link under the pointer: its ink changes as its tooltip shows.
func (r *replyReferences) ink(dest string) (s.Color, bool) {
	switch _, _, isFile := fileDest(dest); {
	case !isFile && !ui.SafeToOpen(dest) && !strings.HasPrefix(dest, "#"):
		return colors.text, true
	case r.over.Get() == dest:
		return referenceInkOver, true
	}
	return referenceInk, true
}

// tip marks the link whose tooltip shows, which the toolkit fills with its title.
func (r *replyReferences) tip(dest string) func(ui.Element) {
	return func(ui.Element) {
		r.over.Set(dest)
		ui.OnCleanup(func() { r.over.Set("") })
	}
}

func (r *replyReferences) icon(dest string, size float32) (markdown.InlineObject, bool) {
	ref, ok := r.at(dest)
	if !ok {
		return markdown.InlineObject{}, false
	}
	mark, side := ref.icon(), inlineIcon*size
	return markdown.InlineObject{
		Width: side + (inlineIconLead+inlineIconGap)*size, Height: side - inlineIconDepth*size, Depth: inlineIconDepth * size,
		Draw: func(p *ui.Painter, box ui.Rect) {
			ink := referenceInk
			if r.over.Peek() == dest {
				ink = referenceInkOver
			}
			p.Icon(mark, ui.Rect{X: box.X + inlineIconLead*size, Y: box.Y, W: side, H: side}, ink)
		},
	}, true
}
