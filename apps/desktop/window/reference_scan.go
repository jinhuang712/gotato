package window

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/jinhuang712/gotato/harness/contract"
)

// referenceForm finds what may be a reference in prose: the mark of a file
// that was handed over, or a name with an ending.
var referenceForm = regexp.MustCompile(contract.AttachmentMark.String() + `|[~\p{L}\p{N}_.@+/-]*\.[A-Za-z0-9]{1,10}\b` + lineForm + `?`)

// scan finds the references of a source in the blocks the toolkit read it as.
type scan struct {
	known
	src string
	// live says that more of the source is to come, so that its last word may not
	// be whole.
	live bool
	refs []reference
}

// references are those of a whole text, in order.
func (k known) references(text string) []reference {
	doc := parser.Parse(text)
	sc := scan{known: k, src: text}
	for i := range doc.Len() {
		sc.block(doc, i)
	}
	return sc.refs
}

// block adds the references of a block that holds words.
func (sc *scan) block(doc *parser.Document, i int) {
	b := doc.Block(i)
	switch b.Kind {
	case parser.Paragraph, parser.Heading, parser.TableCell:
	default:
		return
	}
	in, from := doc.Inlines(i), len(sc.refs)
	sc.inlines(in, 0, len(in))
	if from == len(sc.refs) {
		return
	}
	sc.placePictures(doc, i, in, sc.refs[from:])
}

// An image written within a table or a list goes below the whole block.
// Inserting another paragraph in a cell would split the table.
func (sc *scan) placePictures(doc *parser.Document, i int, in []parser.Inline, refs []reference) {
	block := doc.Block(i)
	top := block
	for top.Parent != 0 {
		top = doc.Block(top.Parent)
	}
	end := top.End
	if doc.Block(top.Next-1).Kind == parser.TableCell {
		// The parser stops at the last cell, before the closing pipe,
		// even when the table ends a list or a quote.
		rest, _, _ := strings.Cut(sc.src[end:], "\n")
		end += len(rest)
	}
	loads := func(r reference) bool { return r.picture && r.url == "" && sc.shows(r.file.Path) }
	alone := block.Parent == 0 && onlyPictures(in) && !slices.ContainsFunc(refs, func(r reference) bool { return !loads(r) })
	whole := !sc.live || top.Next < doc.Len()
	for j, r := range refs {
		switch {
		case alone:
			refs[j].alone = end
		case whole && loads(r):
			refs[j].under = end
			refs[j].nested = block.Parent != 0
		}
	}
}

// onlyPictures reports whether a paragraph holds images alone.
func onlyPictures(in []parser.Inline) bool {
	pictures := 0
	for k := 0; k < len(in); k = in[k].Next {
		switch in[k].Kind {
		case parser.Image:
			pictures++
		case parser.SoftBreak, parser.LineBreak:
		default:
			if strings.TrimSpace(in[k].Text) != "" || in[k].Kind != parser.Text {
				return false
			}
		}
	}
	return pictures > 0
}

// inlines adds the references among the inlines from up to to.
func (sc *scan) inlines(in []parser.Inline, from, to int) {
	for k := from; k < to; {
		n := &in[k]
		next := n.Next
		switch n.Kind {
		case parser.Text, parser.Mention, parser.Reference:
			next = sc.wordRun(in, k, to)
		case parser.Code:
			if !sc.live || n.End < len(sc.src) || strings.HasSuffix(sc.src, "`") {
				sc.file(n.Text, n.Start, n.End)
			}
		case parser.Link, parser.Image:
			sc.link(in, k)
		case parser.Emphasis, parser.Strong, parser.Strikethrough:
			sc.inlines(in, k+1, next)
		}
		k = next
	}
}

// wordRun rejoins consecutive pieces such as the two sides of "#1".
func (sc *scan) wordRun(in []parser.Inline, at, to int) int {
	end, next := in[at].End, in[at].Next
	for next < to && isWords(in[next].Kind) && in[next].Start == end {
		end, next = in[next].End, in[next].Next
	}
	sc.prose(in[at].Start, end)
	return next
}

func isWords(kind parser.InlineKind) bool {
	return kind == parser.Text || kind == parser.Mention || kind == parser.Reference
}

// file adds the reference of words, which stand from start up to end, when they
// are the path of a file.
func (sc *scan) file(words string, start, end int) bool {
	path, tail, line := splitLine(words)
	found, ok := sc.find(path)
	if ok {
		sc.refs = append(sc.refs, reference{start: start, end: end, words: words, file: sc.handedAt(found), line: line, tail: tail})
	}
	return ok
}

// prose adds the references among the words from start up to end.
func (sc *scan) prose(start, end int) {
	words := sc.src[start:end]
	for _, at := range referenceForm.FindAllStringSubmatchIndex(words, -1) {
		from, to := start+at[0], start+at[1]
		if at[2] >= 0 {
			sc.mark(words[at[2]:at[3]], from, to)
		} else {
			sc.pathInWords(from, to)
		}
	}
}

func (sc *scan) mark(label string, from, to int) {
	for _, f := range sc.files {
		if f.Label == label && f.Path != "" {
			sc.refs = append(sc.refs, reference{start: from, end: to, words: sc.src[from:to], file: sc.handedAt(f.Path)})
			return
		}
	}
}

func (sc *scan) pathInWords(from, to int) {
	if to == len(sc.src) && sc.live || to < len(sc.src) && strings.IndexByte("-_/@+~", sc.src[to]) >= 0 {
		return
	}
	for skip := range wordStarts(sc.src[from:to]) {
		if sc.file(sc.src[from+skip:to], from+skip, to) {
			return
		}
	}
}

// wordStarts are where a name may start in a run of letters: at its start, and
// where Chinese, which puts no space before a name, turns to Latin or back.
func wordStarts(run string) func(yield func(int) bool) {
	return func(yield func(int) bool) {
		was := false
		for i, r := range run {
			is := unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
			if (i == 0 || is != was) && !yield(i) {
				return
			}
			was = is
		}
	}
}

// link adds the link or the image in[k] when it goes to a file or to an address.
func (sc *scan) link(in []parser.Inline, k int) {
	n := in[k]
	if n.Pending || n.Dest == "" || strings.HasPrefix(n.Dest, "#") {
		return
	}
	r := reference{url: n.Dest}
	if !isWeb(n.Dest) {
		local, ok := sc.linked(n.Dest)
		if !ok {
			return
		}
		r = local
	}
	r.start, r.end, r.picture = n.Start, n.End, n.Kind == parser.Image
	r.words = parser.PlainText(in[k+1 : n.Next])
	r.label = sc.linkLabel(in, k)
	// A label that says the path again gives way to the name.
	if path, tail, _ := splitLine(r.words); r.url == "" && strings.HasSuffix(r.file.Path, "/"+strings.TrimPrefix(strings.TrimPrefix(path, "./"), "/")) {
		r.label, r.tail = "", tail
	}
	if strings.TrimSpace(r.words) == "" {
		r.words, r.label, r.tail = r.url, "", ""
	}
	sc.refs = append(sc.refs, r)
}

// linkLabel keeps inline formatting in a link's label. An address that
// stands for itself has no label of its own.
func (sc *scan) linkLabel(in []parser.Inline, k int) string {
	n := in[k]
	if n.Auto || n.Next <= k+1 {
		return ""
	}
	last := k + 1
	for in[last].Next < n.Next {
		last = in[last].Next
	}
	return sc.src[in[k+1].Start:in[last].End]
}
