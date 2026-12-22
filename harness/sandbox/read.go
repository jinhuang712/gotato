package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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

// imageExtensions are the file extensions read refuses as images.
var imageExtensions = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".tif", ".tiff", ".heic"}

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
	path := t.s.resolvePath(use.SessionID, ws, args.Path)
	meta := t.s.pathMeta(use.SessionID, path)
	mode := t.s.shellMode()
	if failure := checkReadable(path, mode); failure != "" {
		return failedResult(failure, meta), nil
	}
	text, lines, failure := readWindow(path, args.Offset, args.Limit, mode)
	if failure != "" {
		return failedResult(failure, meta), nil
	}
	meta[contract.MetaLines] = lines
	return okResult(text, meta), nil
}

// pathMeta builds standard file-tool result metadata, marking Scratchpad paths
// consistently across read and view so downstream hooks ignore Scratchpad files.
func (s *Sandbox) pathMeta(session models.SessionID, path string) map[string]string {
	meta := map[string]string{contract.MetaPath: path}
	if scratch, _ := s.scratchPath(session, path); scratch != "" {
		meta[contract.MetaScratchpad] = "true"
	}
	return meta
}

// checkReadable returns why path cannot be read as text, or "".
func checkReadable(path string, mode shellMode) string {
	if failure := checkFile(path, mode); failure != "" {
		return failure
	}
	// [LIMITATION] read returns text alone; an image is view's.
	if slices.Contains(imageExtensions, strings.ToLower(filepath.Ext(path))) {
		return fmt.Sprintf("%s is an image, and read returns text only. Look at it with the view tool.", path)
	}
	return ""
}

// checkFile returns why path names no file a tool can read, or "".
func checkFile(path string, mode shellMode) string {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if mode == shellDisabled {
			return fmt.Sprintf("File not found: %s. Check the path.", path)
		}
		return fmt.Sprintf("File not found: %s. Check the path, or look for the file with bash (ls, fd, find).", path)
	}
	if err != nil {
		return fmt.Sprintf("Cannot read %s: %v.", path, err)
	}
	if info.IsDir() {
		if mode == shellDisabled {
			return fmt.Sprintf("%s is a directory, and read returns text files only.", path)
		}
		return fmt.Sprintf("%s is a directory. List it with bash, for example: ls -la %s", path, path)
	}
	return ""
}

// window is the part of a file a read returns.
type window struct {
	first, limit int
	mode         shellMode
	text         strings.Builder
	last         int // the last line returned
	full         bool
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
	line := l.text
	if n < w.first || w.full {
		return true
	}
	if n-w.first >= w.limit {
		w.full = true
		return false
	}
	// Count the last line's content before its newline. A full line at
	// the cap needs no instruction to retrieve a nonexistent remainder.
	if l.whole && w.text.Len()+l.size <= maxReadBytes {
		w.text.Write(line)
		w.last = n
		return true
	}
	w.full = true
	if w.last == 0 {
		cut := line[:runeEnd(line[:maxReadBytes])]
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

// readWindow returns the text of lines offset to offset+limit-1 of path, the
// range as "first-last", or why it cannot.
func readWindow(path string, offset, limit int, mode shellMode) (text, lines, failure string) {
	offset = max(1, offset)
	page := maxResultLines
	if limit > 0 {
		page = min(page, limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", fmt.Sprintf("Cannot read %s: %v.", path, err)
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, readBufferBytes)
	head, _ := r.Peek(binarySniffBytes)
	if bytes.IndexByte(head, 0) >= 0 {
		if mode == shellDisabled {
			return "", "", fmt.Sprintf("%s is a binary file, and read returns text only.", path)
		}
		return "", "", fmt.Sprintf("%s is a binary file, and read returns text only. Inspect it with bash, for example: file %s", path, path)
	}
	w := &window{first: offset, limit: page, mode: mode}
	count, err := eachLine(r, w.add)
	if err != nil {
		return "", "", fmt.Sprintf("Cannot read %s: %v.", path, err)
	}
	if count == 0 {
		return "[The file is empty.]", "0-0", ""
	}
	if w.last == 0 {
		return "", "", fmt.Sprintf("Offset %d is past the end: %s has %d lines.", offset, path, count)
	}
	return w.result(count, limit), fmt.Sprintf("%d-%d", offset, w.last), ""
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
