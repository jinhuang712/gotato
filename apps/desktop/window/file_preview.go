package window

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/apps/desktop/pdf"
	"github.com/jinhuang712/gotato/harness/contract"
)

// This file decides how a file that the person presses is shown, and reads it.
// What it looks like is in file_preview_view.go.

const (
	// previewText is the most bytes of a text that are read, and previewRendered
	// the longest Markdown that is laid out, which happens on the UI thread.
	previewText     = 2 << 20
	previewRendered = 256 << 10
	// previewPicture is the most bytes of a picture that are read, and pictureEdge
	// the most pixels of its longest edge.
	previewPicture = 64 << 20
	pictureEdge    = 8192
)

// fileKind is how a file is shown.
type fileKind int

const (
	// fileUnknown is a folder or a file that only Finder shows.
	fileUnknown fileKind = iota
	// fileOutside is a document that opens in the app the system picks for it.
	fileOutside
	filePicture
	filePDF
	fileMarkdown
	fileHTML
	fileText
)

var (
	// htmlEndings are the endings of the files that a browser shows.
	htmlEndings = []string{".html", ".htm", ".xhtml"}
	// textEndings are those of plain text, beside the languages the toolkit colors.
	textEndings = []string{
		".txt", ".text", ".log", ".out", ".tsv", ".jsonl", ".ndjson", ".rst", ".adoc", ".tex", ".srt", ".vtt",
		".mod", ".sum", ".work", ".lock", ".env", ".gitignore", ".gitattributes", ".dockerignore", ".bat", ".ps1",
	}
)

// kindOfFile is the kind of a file that was handed over. One with no path is a
// picture that was pasted.
func kindOfFile(f handed) fileKind {
	switch {
	case f.Path == "":
		return filePicture
	case f.Kind() == contract.AttachedFolder:
		return fileUnknown
	}
	return kindOfPath(f.Path)
}

// kindOfPath is the kind of the file at path, by its name.
func kindOfPath(path string) fileKind {
	ending := strings.ToLower(filepath.Ext(path))
	lang := syntax.LanguageFor(path)
	switch {
	case contract.IsImage(path):
		return filePicture
	case pdf.Supported && ending == ".pdf":
		return filePDF
	case slices.Contains(previewEndings, ending):
		return fileOutside
	case slices.Contains(htmlEndings, ending):
		return fileHTML
	case lang != nil && lang.Name == "Markdown":
		return fileMarkdown
	case lang != nil, slices.Contains(textEndings, ending):
		return fileText
	}
	return fileUnknown
}

// fileProblem is why a file is not shown, as the end of a sentence.
type fileProblem string

func (p fileProblem) Error() string { return "window: " + string(p) }

const (
	errFileGone      fileProblem = "it was moved or deleted"
	errFileForbidden fileProblem = "you do not have permission to read it"
	errFileUnread    fileProblem = "it could not be read"
	errFileUnplaced  fileProblem = "its full path is not known"
	errFileFolder    fileProblem = "it is a folder"
	errFileSpecial   fileProblem = "it is not an ordinary file"
	errFileBinary    fileProblem = "it is not text"
	errFileUndrawn   fileProblem = "it is not a picture that can be shown here"
	errFileNoPDF     fileProblem = "it is not a PDF that can be shown here"
	errFileLocked    fileProblem = "it needs a password"
	errFileUnopened  fileProblem = "nothing here can open it"
)

// problemOfFile is the fileProblem behind an error, and nil for none.
func problemOfFile(err error) error {
	own, known := errors.AsType[fileProblem](err)
	switch {
	case err == nil:
		return nil
	case known:
		return own
	case errors.Is(err, fs.ErrNotExist):
		return errFileGone
	case errors.Is(err, fs.ErrPermission):
		return errFileForbidden
	}
	return errFileUnread
}

// fileTarget is a file to show over the conversation, at a line of its source,
// counted from 1, unless line is 0. problem, when there is one, is why it cannot be.
type fileTarget struct {
	handed

	line    int
	problem error
}

// previewFile shows a file over the conversation, a text at a line of its source when
// line is one. A file of the conversation's own folder shows on the page of its files.
// An office document opens in its app, and Finder shows a folder and what is not known.
func (a *App) previewFile(f handed, line int) {
	switch kind := kindOfFile(f); {
	case kind == fileUnknown, kind == fileOutside:
		a.handOver(f)
	case f.Path != "" && a.ownFile(f.Path):
		a.viewCode(f.Path, max(line, 0))
	default:
		a.showFile(&fileTarget{handed: f, line: max(line, 0)})
	}
}

// showFile stands a file over the conversation, which a new one has too.
func (a *App) showFile(t *fileTarget) {
	a.panes.stand(pane{kind: paneInspection, target: inspectionTarget{file: t}})
}

// handOver gives a file to the system: a document and a page of HTML to the app it
// picks for them, and anything else to Finder.
func (a *App) handOver(f handed) {
	asked := a.stands()
	go func() {
		// [LIVENESS] a disk that sleeps or is far away answers when it can, which the window does not wait for.
		opens, err := opensOutside(f.Path)
		a.daemon.post(func() {
			// [CONTRACT] a person who went elsewhere meanwhile stays there.
			if a.stands() != asked {
				return
			}
			switch o := a.opener; {
			case err != nil:
				a.showFile(&fileTarget{handed: f, problem: problemOfFile(err)})
			case opens && o.open != nil:
				o.open(f.Path)
			case o.reveal != nil:
				o.reveal(f.Path)
			default:
				a.showFile(&fileTarget{handed: f, problem: errFileUnopened})
			}
		})
	}()
}

// opensOutside reports whether the system may open what is at path, which it finds
// out on the disk.
func opensOutside(path string) (bool, error) {
	info, err := statFile(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, err
	}
	behind, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	kind := kindOfPath(path)
	// [SECURITY] opening a script or an app would run it, and a link named as a document may lead to one.
	return (kind == fileOutside || kind == fileHTML || kind == filePDF) && kindOfPath(behind) == kind, nil
}

// statFile is what is at path, following links.
func statFile(path string) (fs.FileInfo, error) {
	// [SECURITY] a path may be the Agent's words: one that is not whole, as an address is not, names no file and is not completed to one.
	if !filepath.IsAbs(path) {
		return nil, errFileUnplaced
	}
	return os.Stat(path)
}

// fileContent is what was read of a file.
type fileContent struct {
	// problem is why there is nothing to show.
	problem error
	picture *ui.Bitmap
	// pages are the sizes of the pages of a PDF.
	pages []pdf.Size
	// text is the whole text and lines are its lines. widest is the one that takes
	// the most room, and size the bytes of a file of which only the start was read.
	text   string
	lines  []sourceLine
	widest string
	size   int
}

// sourceLine is a line of a text, by its number from 1, with the state in which
// the coloring of its language comes to it.
type sourceLine struct {
	no    int
	state uint64
	text  string
}

// readFile reads a file to show it. It blocks, until ctx ends for what the system
// draws.
func readFile(ctx context.Context, f handed, draw previewer) *fileContent {
	var got fileContent
	var err error
	switch kindOfFile(f) {
	case filePicture:
		got.picture, err = readPicture(ctx, f, draw)
	case fileOutside:
		got.picture, err = readOutside(ctx, f.Path, draw)
	case filePDF:
		got.pages, err = readPages(f.Path)
	default:
		err = got.readText(f.Path)
	}
	if err != nil {
		return &fileContent{problem: problemOfFile(err)}
	}
	return &got
}

// readStart reads the first bytes of the file at path, most at the most, and tells
// the size of all of it.
func readStart(path string, most int64) (data []byte, size int64, err error) {
	info, err := statFile(path)
	if err == nil {
		err = ordinary(info)
	}
	if err != nil {
		// [LIVENESS] opening a pipe waits for someone to write to it.
		return nil, 0, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = file.Close() }()
	// [LIVENESS] what was a file may be a device by now, which never ends.
	if info, err = file.Stat(); err == nil {
		err = ordinary(info)
	}
	if err != nil {
		return nil, 0, err
	}
	data, err = io.ReadAll(io.LimitReader(file, most))
	return data, info.Size(), err
}

// ordinary is why info is not that of a file that can be read, or nil.
func ordinary(info fs.FileInfo) error {
	switch {
	case info.IsDir():
		return errFileFolder
	case !info.Mode().IsRegular():
		return errFileSpecial
	}
	return nil
}

// readText reads the text at path, or the start of a long one.
func (r *fileContent) readText(path string) error {
	data, size, err := readStart(path, previewText)
	if err != nil {
		return err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return errFileBinary
	}
	if size > int64(len(data)) {
		r.size = int(size)
	}
	r.text = strings.ToValidUTF8(strings.TrimPrefix(string(data), "\ufeff"), string(utf8.RuneError))
	r.readLines(syntax.LanguageFor(path))
	return nil
}

// readLines parts the text into its lines, and colors them as far as each line
// needs to know of those before it.
func (r *fileContent) readLines(lang *syntax.Language) {
	var state uint64
	var tokens []syntax.Token
	most := -1
	for line := range strings.Lines(r.text) {
		text, _ := splitEnding(line)
		runes := []rune(text)
		// [LIVENESS] a file may be one line of a megabyte, which takes seconds to lay out.
		if len(runes) > outputLine {
			runes = runes[:outputLine]
			text = string(runes) + "…"
		}
		r.lines = append(r.lines, sourceLine{no: len(r.lines) + 1, state: state, text: text})
		if columns := columnsOf(runes) + (sourceTab-1)*strings.Count(text, "\t"); columns > most {
			r.widest, most = text, columns
		}
		if lang != nil {
			tokens, state = lang.Tokenizer.Tokenize(text, state, tokens[:0])
		}
	}
}

// readPicture is the picture in a file with all its pixels, up to pictureEdge. The
// system draws the formats that the toolkit does not read.
func readPicture(ctx context.Context, f handed, draw previewer) (*ui.Bitmap, error) {
	data, size := f.Data, int64(len(f.Data))
	if f.Path != "" {
		var err error
		if data, size, err = readStart(f.Path, previewPicture); err != nil {
			return nil, err
		}
	}
	if size <= previewPicture {
		if picture, err := decodePicture(data); err == nil {
			return picture, nil
		}
	}
	if f.Path == "" {
		return nil, errFileUndrawn
	}
	return drawnBySystem(ctx, f.Path, draw)
}

// readOutside is the first page of a document, or the first frame of a film, which the
// system draws.
func readOutside(ctx context.Context, path string, draw previewer) (*ui.Bitmap, error) {
	if _, _, err := readStart(path, 1); err != nil {
		return nil, err
	}
	return drawnBySystem(ctx, path, draw)
}

// drawnBySystem is the picture that the system makes of a file.
func drawnBySystem(ctx context.Context, path string, draw previewer) (*ui.Bitmap, error) {
	if draw == nil {
		return nil, errFileUndrawn
	}
	img, err := draw(ctx, path, pictureEdge)
	if err != nil {
		return nil, errFileUndrawn
	}
	return ui.NewBitmap(img), nil
}

// decodePicture is the picture in data, upright.
func decodePicture(data []byte) (*ui.Bitmap, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// [LIVENESS] a small file can claim a picture that takes the machine's memory.
	if config.Width*config.Height > thumbSource {
		return nil, errFileUndrawn
	}
	return ui.DecodeBitmapScaled(data, pictureEdge)
}

// titleOf is the name of a file, and beside it the folder it is in. One that was
// pasted has the name of its chip, and no folder that the person knows.
func (a *App) titleOf(f handed) (name, folder string) {
	name = f.name()
	switch {
	case name == (handed{}).name():
		return cmp.Or(f.Plain(), "Pasted image"), ""
	case !filepath.IsAbs(f.Path):
		return name, ""
	}
	return name, a.short(filepath.Dir(f.Path))
}
