package window

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A reference is a file or an address that a message names among its words. It
// shows as an icon and a name in the ink of a link, and a press opens it. The
// Markdown of the message is read by the toolkit's own parser, so that a path in
// a block of code is code, in a message of the person as in a reply.
type reference struct {
	// start and end are its bytes in the source.
	start, end int
	// words are what it says in the source, without the marks of Markdown, and
	// label the Markdown of a link's label that says more than which file it is.
	words, label string
	// file is the file it names, and lines those of it that it names. url is the
	// address of one that names no file.
	file  handed
	lines lineRange
	url   string
	// picture says that it is written as an image. alone is where its paragraph
	// ends when that holds images alone, and under where the picture goes that
	// stands under the prose naming it. Both are 0 otherwise.
	picture      bool
	alone, under int
	// A nested picture needs its link to tie it to its list item or cell.
	nested bool
}

// lineForm is how a path names a line or several, such as ":12", ":12-20", "#L12" or
// "#L12-L20". Its groups are the first line and the last, in the one form and the other.
const lineForm = `(?:#:?L(\d+)(?:C\d+)?(?:[-–]L?(\d+)(?:C\d+)?)?|:(\d+)(?:[-–](\d+))?(?:[:-]\d+)*)`

var lineTail = regexp.MustCompile(lineForm + `$`)

// splitLine parts a path from the lines it names.
func splitLine(target string) (string, lineRange) {
	at := lineTail.FindStringSubmatch(target)
	if at == nil {
		return target, lineRange{}
	}
	path := strings.TrimSuffix(target, at[0])
	first, err := strconv.Atoi(at[1] + at[3])
	if err != nil {
		return path, lineRange{}
	}
	lines := lineAt(first)
	if last, err := strconv.Atoi(at[2] + at[4]); err == nil && first > 0 && last > first {
		lines.to = last + 1
	}
	return path, lines
}

// lineMark is the character of marksFont that stands between the name of a file and the
// lines that a message names in it: a small square. lineTo stands between the first of
// several and the last, and keeps the two on one line.
const (
	lineMark = "\U000F0001"
	lineTo   = "–\u2060"
)

// shownLines finds the lines of a file as shown writes them. Its groups are their numbers.
var shownLines = regexp.MustCompile(chipGlue + lineMark + `([0-9]+)(?:` + lineTo + `([0-9]+))?`)

// numbers are the lines by their numbers, as "17" or "17–19".
func (r lineRange) numbers() string {
	if r.to-r.from > 1 {
		return strconv.Itoa(r.from) + "–" + strconv.Itoa(r.to-1)
	}
	return strconv.Itoa(r.from)
}

// shown are the lines as they stand after the name of their file, and "" for none.
func (r lineRange) shown() string {
	if r == (lineRange{}) {
		return ""
	}
	return chipGlue + lineMark + strings.Replace(r.numbers(), "–", lineTo, 1)
}

// said are the lines in words after the path of their file, and "" for none.
func (r lineRange) said() string {
	switch r.to - r.from {
	case 0:
		return ""
	case 1:
		return ", line " + r.numbers()
	}
	return ", lines " + r.numbers()
}

// partLines parts the name that a reference shows from its lines, "" for none.
func partLines(name string) (file, lines string) {
	if at := shownLines.FindStringIndex(name); at != nil {
		return name[:at[0]], name[at[0]:]
	}
	return name, ""
}

// pathLines is text with the lines of its references as a path writes them, which other
// programs read: "chip.go:12-20".
func pathLines(text string) string {
	return shownLines.ReplaceAllStringFunc(text, func(shown string) string {
		at := shownLines.FindStringSubmatch(shown)
		if at[2] == "" {
			return ":" + at[1]
		}
		return ":" + at[1] + "-" + at[2]
	})
}

// isWeb reports whether address is one the browser opens.
func isWeb(address string) bool {
	scheme, _, ok := strings.Cut(address, "://")
	return ok && (strings.EqualFold(scheme, "https") || strings.EqualFold(scheme, "http"))
}

// known is what tells the files of a message from its other words: the folder the
// conversation worked in, "" when that is not known, the files handed over up to
// the message, and the paths its tools worked on.
type known struct {
	folder string
	// located records the folder at the message, including a known empty one.
	located bool
	files   []contract.Attachment
	paths   []string
	// home is the person's home directory, which a tip writes as "~".
	home string
	// there keeps which paths are files while a reply streams, and nil keeps
	// none.
	there map[string]bool
}

// knownAt is what a conversation knew at the message it.
func (h *handing) knownAt(cv *conversation, it *timeline.Item) known {
	k := known{files: slices.Clone(it.Files), home: h.home}
	items := cv.shown().Items
	end := slices.IndexFunc(items, func(other *timeline.Item) bool { return other.ID == it.ID })
	if end < 0 {
		end = len(items)
	}
	for _, at := range items[:end] {
		k.files = append(k.files, at.Files...)
		if at.Tool != nil && filepath.IsAbs(at.Tool.Metadata[contract.MetaPath]) {
			k.paths = append(k.paths, at.Tool.Metadata[contract.MetaPath])
		}
	}
	k.folder, k.located = h.folderAt(cv, items, end)
	return k
}

// folderAt follows recorded moves. In an old history without a starting
// folder, never point an earlier reference into the later folder.
func (h *handing) folderAt(cv *conversation, items []*timeline.Item, end int) (string, bool) {
	for i := min(end, len(items)-1); i >= 0; i-- {
		if place := items[i].Moved; place != nil {
			return place.Folder, true
		}
	}
	if cv.firstFolder != nil {
		return *cv.firstFolder, true
	}
	if slices.ContainsFunc(items[end:], func(at *timeline.Item) bool { return at.Moved != nil }) {
		return "", true
	}
	info, ok := h.convs.session(cv.id)
	return info.Workspace, ok
}

// folderNow is the folder of k, which the list of conversations gives unless the
// history does. A binding that calls it follows the list.
func (h *handing) folderNow(k known, cv *conversation) string {
	if k.located {
		return k.folder
	}
	info, _ := h.convs.session(cv.id)
	return info.Workspace
}

// handedAt is the file at path, as it was handed over when it was. Any other has
// no Label.
func (k known) handedAt(path string) handed {
	f := contract.Attachment{Path: path}
	if at := slices.IndexFunc(k.files, func(f contract.Attachment) bool { return f.Path == path }); at >= 0 {
		f = k.files[at]
	}
	return handed{Attachment: f, key: keyOf(f)}
}

// isFile reports whether path is a file.
func (k known) isFile(path string) bool {
	if is, ok := k.there[path]; ok {
		return is
	}
	info, err := os.Stat(path)
	is := err == nil && info.Mode().IsRegular()
	if k.there != nil {
		k.there[path] = is
	}
	return is
}

// localPath resolves a path from the message's folder, never from the
// Desktop process working directory.
func (k known) localPath(name string) string {
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		name = filepath.Join(home, rest)
	}
	if name == "" || strings.HasPrefix(name, "//") {
		return ""
	}
	here := filepath.Clean(name)
	if !filepath.IsAbs(here) {
		if k.folder == "" {
			return ""
		}
		here = filepath.Join(k.folder, name)
	}
	// [SECURITY] macOS may mount a remote host on a lookup under these directories.
	if strings.HasPrefix(here, "/net/") || strings.HasPrefix(here, "/Network/") {
		return ""
	}
	return here
}

// In prose a basename can also refer to an attachment or a tool path.
// Explicit links always keep their target, even when it is missing.
func (k known) find(name string) (string, bool) {
	here := k.localPath(name)
	if strings.Contains(name, "/") {
		return here, here != "" && k.isFile(here)
	}
	found := k.namedFiles(name, here)
	slices.Sort(found)
	found = slices.Compact(found)
	if len(found) == 1 {
		return found[0], true
	}
	return "", false
}

// namedFiles collects possible matches for a basename in prose.
func (k known) namedFiles(name, here string) []string {
	var found []string
	if here != "" && k.isFile(here) {
		found = append(found, here)
	}
	for _, path := range k.paths {
		if strings.HasSuffix(path, "/"+name) && k.isFile(path) {
			found = append(found, path)
		}
	}
	for _, f := range k.files {
		if strings.HasSuffix(f.Path, "/"+name) {
			found = append(found, f.Path)
		}
	}
	return found
}

// linked is the file a link goes to, and false when it goes to none.
func (k known) linked(dest string) (f reference, ok bool) {
	path, lines := linkPath(dest)
	path = k.localPath(path)
	if path == "" {
		return reference{}, false
	}
	return reference{file: k.handedAt(path), lines: lines}, true
}

// linkPath decodes a local Markdown destination and the lines it names, if any.
func linkPath(dest string) (string, lineRange) {
	if u, err := url.Parse(dest); err == nil && u.Scheme == "file" {
		// [SECURITY] a file of another host would reach the network.
		if u.Host != "" && u.Host != "localhost" {
			return "", lineRange{}
		}
		if u.Fragment == "" {
			return splitLine(u.Path)
		}
		_, lines := splitLine("#" + u.Fragment)
		return u.Path, lines
	}
	path, lines := splitLine(dest)
	path, _, _ = strings.Cut(path, "#")
	path, _, _ = strings.Cut(path, "?")
	plain, err := url.PathUnescape(path)
	first, _, _ := strings.Cut(plain, "/")
	if err != nil || strings.Contains(first, ":") {
		return "", lineRange{}
	}
	return plain, lines
}

// dest is where the link of a file goes, which fileDest reads.
func (r reference) dest() string {
	u := url.URL{Scheme: "file", Path: r.file.Path}
	if r.lines != (lineRange{}) {
		u.Fragment = fmt.Sprintf("L%d-L%d", r.lines.from, r.lines.to-1)
	}
	// Markdown would read "&lt;" in a path as an entity.
	return strings.ReplaceAll(u.String(), "&", "%26")
}

// fileDest is the path and the lines of a link that dest made.
func fileDest(dest string) (path string, lines lineRange, ok bool) {
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "file" || u.Host != "" || !filepath.IsAbs(u.Path) {
		return "", lineRange{}, false
	}
	_, lines = splitLine("#" + u.Fragment)
	return u.Path, lines, true
}

// place is where a reference goes, as its tip says it to a person with that home.
func (r reference) place(home string) string {
	if r.url != "" {
		return r.url
	}
	return underHome(r.file.Path, home) + r.lines.said()
}

// name is the file as a message names it with its last depth folders. A picture
// that was pasted has a name that says nothing, and is named by its Label.
func (r reference) name(depth int) string {
	base := filepath.Base(r.file.Path)
	if r.file.Label != "" && (r.file.Path == "" || strings.HasPrefix(base, contract.PastedPrefix)) {
		return r.file.Plain()
	}
	names := strings.Split(strings.Trim(r.file.Path, "/"), "/")
	return strings.Join(names[max(0, len(names)-1-depth):], "/")
}

// shownNames are the words the references of one message show: the label of a
// link that says something, the address, or the name of the file with as many of
// its folders as tell it from the others.
func shownNames(refs []reference) []string {
	// alike holds the files of each name, each once.
	alike := map[string][]reference{}
	for _, r := range refs {
		name := r.name(0)
		if r.url == "" && !slices.ContainsFunc(alike[name], func(o reference) bool { return o.file.Path == r.file.Path }) {
			alike[name] = append(alike[name], r)
		}
	}
	names := make([]string, len(refs))
	for i, r := range refs {
		if r.url != "" || r.label != "" {
			names[i] = r.words
			continue
		}
		names[i] = r.distinctName(alike[r.name(0)]) + r.lines.shown()
	}
	return names
}

func (r reference) distinctName(others []reference) string {
	depth := 0
	for r.name(depth+1) != r.name(depth) && slices.ContainsFunc(others, func(o reference) bool {
		return o.file.Path != r.file.Path && o.name(depth) == r.name(depth)
	}) {
		depth++
	}
	return r.name(depth)
}
