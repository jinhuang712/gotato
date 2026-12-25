package contract

import (
	"bytes"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Attachment is a file the person hands over with a message. The message's
// text names it where the person put it, by its Label in brackets, such as
// "[Image #1]", and the Daemon ends the message with one line for each file:
// the mark, the path and the Note. The model opens the file by its path.
type Attachment struct {
	// Label names the file in the conversation: its kind and a number, such as
	// "Image #1". The Daemon gives the file another number, in the text too, when
	// the conversation has the label for another file.
	Label string `json:"label"`
	// Path is the file on the Daemon's machine. It is empty in a request that
	// carries Data.
	Path string `json:"path,omitempty"`
	// Data is a file that has no path, such as an image from the clipboard.
	// The Daemon keeps it for as long as a Session needs it.
	Data []byte `json:"data,omitempty"`
	// Note is the file's format and size. The Daemon writes it.
	Note string `json:"note,omitempty"`
}

// The kinds of file a Label starts with.
const (
	AttachedImage  = "Image"
	AttachedFile   = "File"
	AttachedFolder = "Folder"
)

// imageEndings are the endings of the files that are handed over as images.
var imageEndings = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".tiff", ".tif", ".bmp"}

// IsImage reports whether the file at path is handed over as AttachedImage, by
// its ending.
func IsImage(path string) bool {
	return slices.Contains(imageEndings, strings.ToLower(filepath.Ext(path)))
}

// PastedPrefix starts the name of a file that had no path, which the Daemon
// keeps.
const PastedPrefix = "pasted-"

// attachedLabel is the form of a Label.
const attachedLabel = `(?:` + AttachedImage + `|` + AttachedFile + `|` + AttachedFolder + `) #[1-9][0-9]{0,5}`

// AttachmentMark finds the marks in a text. Its one group is the Label.
var AttachmentMark = regexp.MustCompile(`\[(` + attachedLabel + `)\]`)

var (
	// labelForm is a whole Label, and attachedLine the line of a file at the
	// end of a message.
	labelForm    = regexp.MustCompile(`^` + attachedLabel + `$`)
	attachedLine = regexp.MustCompile(`^\[(` + attachedLabel + `)\]: (.+) \(([^()]*)\)$`)
)

// LabelOf is the Label of the file of a kind that is the nth of its
// conversation.
func LabelOf(kind string, n int) string { return kind + " #" + strconv.Itoa(n) }

// Kind is the kind of file the Label names.
func (a Attachment) Kind() string {
	kind, _, _ := strings.Cut(a.Label, " ")
	return kind
}

// Number is the number of the Label, and 0 for one with none.
func (a Attachment) Number() int {
	_, number, _ := strings.Cut(a.Label, "#")
	n, _ := strconv.Atoi(number)
	return n
}

// Mark is the Attachment as a text names it.
func (a Attachment) Mark() string { return "[" + a.Label + "]" }

// Marks are the marks of files, which stand for the text of a message that holds
// files alone.
func Marks(files []Attachment) string {
	marks := make([]string, len(files))
	for i, f := range files {
		marks[i] = f.Mark()
	}
	return strings.Join(marks, " ")
}

// Plain is the Label as a person reads it, such as "Image 1".
func (a Attachment) Plain() string { return strings.Replace(a.Label, "#", "", 1) }

// PlainMarks returns text as a person reads it: each mark of one of files is
// its Plain name.
func PlainMarks(text string, files []Attachment) string {
	for _, f := range files {
		text = strings.ReplaceAll(text, f.Mark(), f.Plain())
	}
	return text
}

// RenameMarks returns text with the mark of each label of names in the words of
// the label it names.
func RenameMarks(text string, names map[string]string) string {
	return AttachmentMark.ReplaceAllStringFunc(text, func(mark string) string {
		label := strings.Trim(mark, "[]")
		if to, ok := names[label]; ok {
			label = to
		}
		return "[" + label + "]"
	})
}

// Renumber says which label each of files is to have, by the one it has, in a
// conversation that holds the files of held: its own, unless held gave that to
// another file. It then gets the label that held gives the same file, or the next
// number after all in use.
func Renumber(files, held []Attachment) (names map[string]string) {
	last := 0
	for _, f := range slices.Concat(files, held) {
		last = max(last, f.Number())
	}
	names = make(map[string]string, len(files))
	for _, f := range files {
		names[f.Label] = f.Label
		// [DATA-LOSS] two files under one label would send the one the person did not mean.
		if !slices.ContainsFunc(held, func(other Attachment) bool { return other.Label == f.Label && !f.isSame(other) }) {
			continue
		}
		at := slices.IndexFunc(held, func(other Attachment) bool {
			return other.Label != f.Label && other.Kind() == f.Kind() && f.isSame(other)
		})
		if at >= 0 {
			names[f.Label] = held[at].Label
			continue
		}
		last++
		names[f.Label] = LabelOf(f.Kind(), last)
	}
	return names
}

// isSame reports whether two Attachments are one file: by the path, or by what
// they hold when neither has one.
func (a Attachment) isSame(other Attachment) bool {
	return a.Path == other.Path && (a.Path != "" || bytes.Equal(a.Data, other.Data))
}

// Valid reports whether the Attachment can be written into a message and read
// back from it: its Label has the form of one, and its Path is one line.
func (a Attachment) Valid() bool {
	return labelForm.MatchString(a.Label) && !strings.ContainsAny(a.Path, "\r\n")
}

// JoinAttachments returns the message of a text and the files it names.
func JoinAttachments(text string, files []Attachment) string {
	if len(files) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(text, " \t\r\n"))
	b.WriteString("\n")
	for _, f := range files {
		b.WriteString("\n" + f.Mark() + ": " + f.Path + " (" + f.Note + ")")
	}
	return b.String()
}

// SplitAttachments returns the text of a message as the person wrote it and
// the files it ends with, the inverse of JoinAttachments and of JoinRemember.
// A message that ends with no file is all text.
func SplitAttachments(message string) (text string, files []Attachment) {
	lines := strings.Split(message, "\n")
	first := len(lines)
	for first > 0 {
		m := attachedLine.FindStringSubmatch(lines[first-1])
		if m == nil {
			break
		}
		files = append(files, Attachment{Label: m[1], Path: m[2], Note: m[3]})
		first--
	}
	if len(files) == 0 || first == 0 || lines[first-1] != "" {
		return withoutRemember(message), nil
	}
	slices.Reverse(files)
	return withoutRemember(strings.Join(lines[:first-1], "\n")), files
}
