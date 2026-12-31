package window

import (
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
	// file is the file it names, at line when that is not 0, which tail writes
	// as the source does. url is the address of one that names no file.
	file handed
	line int
	tail string
	url  string
	// picture says that it is written as an image. alone is where its paragraph
	// ends when that holds images alone, and under where the picture goes that
	// stands under the prose naming it. Both are 0 otherwise.
	picture      bool
	alone, under int
	// A nested picture needs its link to tie it to its list item or cell.
	nested bool
}

// lineForm is how a path names a line, such as ":12", "#L12" or "#L12-L20".
const lineForm = `(?:#:?L(\d+)(?:C\d+)?(?:-L?\d+(?:C\d+)?)?|:(\d+)(?:[:-]\d+)*)`

var lineTail = regexp.MustCompile(lineForm + `$`)

// splitLine parts a path from the line it names, which tail writes as target
// does.
func splitLine(target string) (path, tail string, line int) {
	at := lineTail.FindStringSubmatchIndex(target)
	if at == nil {
		return target, "", 0
	}
	digits := max(at[2], at[4])
	line, _ = strconv.Atoi(target[digits:max(at[3], at[5])])
	return target[:at[0]], target[at[0]:], line
}

// lineMark stands between the name of a file and the line that a message names in it, and
// lineTo between the first and the last of several: "chip.go L12–20".
const (
	lineMark = "\u00a0L"
	lineTo   = "–"
)

var (
	// lastLine finds the last of several lines in the tail of a path.
	lastLine = regexp.MustCompile(`^(?:#:?L|:)\d+(?:C\d+)?-L?(\d+)`)
	// shownLines finds the lines of a reference as lines writes them.
	shownLines = regexp.MustCompile(lineMark + `(\d+)(?:` + lineTo + `(\d+))?`)
)

// lines are the lines of a reference as they stand after its name, and "" for none.
func (r reference) lines() string {
	if r.line == 0 {
		return ""
	}
	out := lineMark + strconv.Itoa(r.line)
	if last := lastLine.FindStringSubmatch(r.tail); last != nil {
		out += lineTo + last[1]
	}
	return out
}

// pathLines is text with the lines of its references as a path writes them, which other
// programs read: "chip.go:12-20".
func pathLines(text string) string {
	return shownLines.ReplaceAllStringFunc(text, func(lines string) string {
		return strings.NewReplacer(lineMark, ":", lineTo, "-").Replace(lines)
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
	path, tail, line := linkPath(dest)
	path = k.localPath(path)
	if path == "" {
		return reference{}, false
	}
	return reference{file: k.handedAt(path), line: line, tail: tail}, true
}

// linkPath decodes a local Markdown destination with an optional line number.
func linkPath(dest string) (string, string, int) {
	if u, err := url.Parse(dest); err == nil && u.Scheme == "file" {
		// [SECURITY] a file of another host would reach the network.
		if u.Host != "" && u.Host != "localhost" {
			return "", "", 0
		}
		if u.Fragment == "" {
			return splitLine(u.Path)
		}
		_, tail, line := splitLine("#" + u.Fragment)
		return u.Path, tail, line
	}
	path, tail, line := splitLine(dest)
	path, _, _ = strings.Cut(path, "#")
	path, _, _ = strings.Cut(path, "?")
	plain, err := url.PathUnescape(path)
	first, _, _ := strings.Cut(plain, "/")
	if err != nil || strings.Contains(first, ":") {
		return "", "", 0
	}
	return plain, tail, line
}

// dest is where the link of a file goes, which fileDest reads.
func (r reference) dest() string {
	u := url.URL{Scheme: "file", Path: r.file.Path}
	if r.line > 0 {
		u.Fragment = "L" + strconv.Itoa(r.line)
	}
	// Markdown would read "&lt;" in a path as an entity.
	return strings.ReplaceAll(u.String(), "&", "%26")
}

// fileDest is the path and the line of a link that dest made.
func fileDest(dest string) (path string, line int, ok bool) {
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "file" || u.Host != "" || !filepath.IsAbs(u.Path) {
		return "", 0, false
	}
	line, _ = strconv.Atoi(strings.TrimPrefix(u.Fragment, "L"))
	return u.Path, line, true
}

// place is where a reference goes, as its tip says it to a person with that home.
func (r reference) place(home string) string {
	if r.url != "" {
		return r.url
	}
	return underHome(r.file.Path, home) + r.lines()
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
		names[i] = r.distinctName(alike[r.name(0)]) + r.lines()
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
