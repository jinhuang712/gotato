package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// binarySniffBytes is how much of a file is searched for a NUL byte.
	binarySniffBytes = 8 * 1024
	// readBufferBytes is the size of the buffer a file is read through.
	readBufferBytes = 64 * 1024
)

// readTool is the read tool.
type readTool struct{ s *Sandbox }

// Spec describes read.
func (t readTool) Spec() models.ToolSpec { return cloneSpec(t.s.specs[0]) }

// Execute reads one window of a text file.
func (t readTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return models.ToolResult{}, err
	}
	var args contract.ReadArgs
	ws, failure := t.s.prepare(use, &args)
	if failure != "" {
		return failedResult(failure, nil), nil
	}
	f := t.s.file(use.SessionID, ws, args.Path)
	meta := f.meta()
	text, lines, failure := readWindow(f.path, args.Offset, args.Limit, t.s.shellMode())
	if failure != "" {
		return failedResult(failure, meta), nil
	}
	meta[contract.MetaLines] = lines
	return okResult(text, meta), nil
}

// window is the part of a file a read returns.
type window struct {
	first, limit int
	mode         shellMode
	text         strings.Builder
	last         int // the last line returned
}

// fileLine is one line of a file as nextLine read it.
type fileLine struct {
	text  []byte // the line with its line end, at most maxReadBytes+1 bytes of it
	size  int    // the line's length without its line end
	whole bool   // text holds the whole line
	none  bool   // the file had no more lines
}

// add adds line number n to the window and reports whether the window takes
// more lines.
func (w *window) add(n int, l fileLine) bool {
	if n < w.first {
		return true
	}
	if n-w.first >= w.limit {
		return false
	}
	// Count the last line's content before its newline. A full line at
	// the cap needs no instruction to retrieve a nonexistent remainder.
	if l.whole && w.text.Len()+l.size <= maxReadBytes {
		w.text.Write(l.text)
		w.last = n
		return true
	}
	if w.last == 0 {
		cut := l.text[:runeEnd(l.text[:maxReadBytes])]
		w.text.Write(cut)
		if w.mode == shellEnabled {
			fmt.Fprintf(&w.text, "\n[Line %d was cut at %d of %d bytes. Read the rest with bash, for example: cut -b %d- on that line.]\n",
				n, len(cut), l.size, len(cut)+1)
		} else {
			fmt.Fprintf(&w.text, "\n[Line %d was cut at %d of %d bytes.]\n", n, len(cut), l.size)
		}
		w.last = n
	}
	return false
}

// readWindow returns the text of lines offset to offset+limit-1 of the file at
// path, the range as "first-last", or why it cannot.
func readWindow(path string, offset, limit int, mode shellMode) (text, lines, failure string) {
	f, _, err := open(path)
	if err != nil {
		return "", "", describeUnreadable(path, err, mode)
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, readBufferBytes)
	if failure := describeNoText(path, r, mode); failure != "" {
		return "", "", failure
	}
	page := maxResultLines
	if limit > 0 {
		page = min(page, limit)
	}
	w := &window{first: max(1, offset), limit: page, mode: mode}
	count, err := eachLine(r, w.add)
	switch {
	case err != nil:
		return "", "", describeUnreadable(path, err, mode)
	case count == 0:
		return "[The file is empty.]", "0-0", ""
	case w.last == 0:
		return "", "", fmt.Sprintf("Offset %d is past the end: %s has %d lines.", w.first, path, count)
	}
	return w.result(count, limit), fmt.Sprintf("%d-%d", w.first, w.last), ""
}

// describeNoText says why the file at path, whose bytes r has, is not read as
// text, or "" when it is. Its first bytes tell what it is, whatever its name.
func describeNoText(path string, r *bufio.Reader, mode shellMode) string {
	head, _ := r.Peek(binarySniffBytes)
	switch {
	case sniffImage(head[:min(len(head), headBytes)]).name != "":
		// [LIMITATION] read returns text alone; an image is view's.
		return fmt.Sprintf("%s is an image, and read returns text only. Look at it with the view tool.", path)
	case bytes.IndexByte(head, 0) < 0:
		return ""
	case mode == shellDisabled:
		return fmt.Sprintf("%s is a binary file, and read returns text only.", path)
	}
	return fmt.Sprintf("%s is a binary file, and read returns text only. Inspect it with bash, for example: file %s", path, path)
}

// result keeps the next page within the range requested by the caller.
func (w *window) result(count, limit int) string {
	out := w.text.String()
	if w.last < count {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		// [CONTRACT] the next page of a bounded read must not include lines outside the requested range.
		more := ""
		switch left := limit - (w.last - w.first + 1); {
		case limit <= 0:
			more = fmt.Sprintf(" Read on with offset=%d.", w.last+1)
		case left > 0:
			more = fmt.Sprintf(" Read on with offset=%d and limit=%d.", w.last+1, left)
		}
		out += fmt.Sprintf("[Lines %d-%d of %d.%s]", w.first, w.last, count, more)
	}
	return out
}

// eachLine calls fn with every line of r and returns how many lines r has.
// Once fn returns false the lines are only counted.
func eachLine(r *bufio.Reader, fn func(n int, l fileLine) bool) (int, error) {
	count, want := 0, true
	for {
		l, err := nextLine(r)
		if !l.none {
			count++
			want = want && fn(count, l)
		}
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return count, err
		}
	}
}

// nextLine reads one line, keeping at most maxReadBytes+1 of its bytes.
func nextLine(r *bufio.Reader) (fileLine, error) {
	var l fileLine
	total := 0
	for {
		piece, err := r.ReadSlice('\n')
		total += len(piece)
		if room := maxReadBytes + 1 - len(l.text); room > 0 {
			l.text = append(l.text, piece[:min(room, len(piece))]...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		l.size, l.whole, l.none = total, len(l.text) == total, total == 0
		if err == nil {
			l.size-- // the line end
		}
		return l, err
	}
}

// cloneSpec copies spec so a caller cannot change the Sandbox's.
func cloneSpec(spec models.ToolSpec) models.ToolSpec {
	spec.InputSchema = slices.Clone(spec.InputSchema)
	return spec
}
