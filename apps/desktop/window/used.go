package window

import (
	"cmp"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// usedKind is a kind of what a conversation used: a kind of file, a skill, a web
// page or a search. There is one value of each, and what travels is a pointer to
// it.
type usedKind struct {
	sign

	// file says that it is a kind of file, and endings are those it is told by.
	file    bool
	endings []string
}

// The kinds of file, each with an icon of its own. The endings of the images are
// the ones a file is handed over as an image by (contract.IsImage), and those of
// the other files are any.
var (
	fileDocuments = &usedKind{
		name: "Documents", mark: icon(`<path d="M4.2 2.5h4.6l3 3v6.8a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 12.3V3.7a1.2 1.2 0 0 1 1.2-1.2z"/><path d="M8.6 2.7v3h3"/>`), ink: colors.text2,
		file:    true,
		endings: []string{".pdf", ".doc", ".docx", ".odt", ".rtf", ".pages", ".ppt", ".pptx", ".odp", ".key", ".txt", ".md", ".markdown"},
	}
	fileSheets = &usedKind{
		name: "Spreadsheets", mark: icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M2.5 6.5h11M2.5 9.8h11M6.5 6.5V13"/>`), ink: colors.text2,
		file:    true,
		endings: []string{".xls", ".xlsx", ".ods", ".numbers", ".csv", ".tsv"},
	}
	fileImages = &usedKind{
		name: "Images", mark: icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><circle cx="5.9" cy="6.3" r="1"/><path d="m3 11.5 3-2.8 2 1.7 2.5-2.6 2.8 2.7"/>`), ink: colors.text2,
		file: true,
	}
	fileCode = &usedKind{
		name: "Code", mark: icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M6.6 6.2 5 8l1.6 1.8M9.4 6.2 11 8 9.4 9.8"/>`), ink: colors.text2,
		file: true,
		endings: []string{
			".go", ".py", ".js", ".mjs", ".cjs", ".ts", ".tsx", ".jsx", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp", ".java", ".kt", ".swift",
			".rb", ".php", ".cs", ".lua", ".sh", ".bash", ".zsh", ".fish", ".sql", ".proto", ".m", ".scala", ".dart", ".zig", ".svg",
			".json", ".jsonc", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".env", ".plist", ".xml", ".html", ".htm", ".css", ".scss",
			".mod", ".sum", ".lock",
		},
	}
	fileOther = &usedKind{
		name: "Other", mark: icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M5.4 8h.1M8 8h.1M10.6 8h.1"/>`), ink: colors.text2,
		file: true,
	}
)

// The kinds of the Extensions card and of the Sources card.
var (
	usedSkills   = &usedKind{name: "Skills", mark: iconToolSkill, ink: colors.text2}
	usedPages    = &usedKind{name: "Web pages", mark: iconToolPage, ink: colors.text2}
	usedSearches = &usedKind{name: "Searches", mark: iconSearch, ink: colors.text2}
)

// usedCount is a kind of what a conversation used, and how many of it.
type usedCount struct {
	kind  *usedKind
	count int
}

// usedItem is one thing a conversation used: title is the line the card
// shows, and detail the line under it. address is the address of a web page, and
// empty for what is not one.
type usedItem struct {
	title, detail string
	kind          *usedKind
	address       string
}

// usedCard is what the Extensions and Sources cards show: the count of
// what the conversation used, the kinds that hold something with their counts,
// and the items, latest used first. A card with no items, whose total is 0, is
// not shown.
type usedCard struct {
	total int
	kinds []usedCount
	items []usedItem
}

// codeNames are the files of source that are known by their name, here in
// lower case, and not by their ending.
var codeNames = []string{
	"makefile", "dockerfile", "justfile", "rakefile", "gemfile", "procfile", "cmakelists.txt",
	".gitignore", ".gitattributes", ".editorconfig", ".dockerignore",
}

// fileKindOf is the kind of the file at path, by its ending, case ignored.
func fileKindOf(path string) *usedKind {
	ending := strings.ToLower(filepath.Ext(path))
	switch {
	case contract.IsImage(path):
		return fileImages
	case slices.Contains(codeNames, strings.ToLower(filepath.Base(path))):
		return fileCode
	}
	for _, kind := range []*usedKind{fileDocuments, fileSheets, fileCode} {
		if slices.Contains(kind.endings, ending) {
			return kind
		}
	}
	return fileOther
}

// readFiles are the files a conversation read and did not change, the latest
// first.
func readFiles(l timeline.Ledger) []usedItem {
	changed := make(map[string]bool, len(l.Changed))
	for _, f := range l.Changed {
		changed[f.Path] = true
	}
	var out []usedItem
	for _, path := range slices.Backward(l.Read) {
		if !changed[path] {
			out = append(out, usedItem{title: filepath.Base(path), detail: path, kind: fileKindOf(path)})
		}
	}
	return out
}

// usedExtensions is the Extensions card: the skills a conversation loaded.
func usedExtensions(l timeline.Ledger) usedCard {
	items := make([]usedItem, len(l.Skills))
	for i, skill := range l.Skills {
		items[len(items)-1-i] = usedItem{title: skill, detail: "Skill", kind: usedSkills}
	}
	return usedCardOf(items, usedSkills)
}

// usedSources is the Sources card: the pages a conversation read and the
// searches it made. A page shows its title, or its address without the
// scheme when it stated none, over its host, and a search its words over
// "Search".
func usedSources(l timeline.Ledger) usedCard {
	items := make([]usedItem, len(l.Sources))
	for i, src := range l.Sources {
		item := usedItem{title: src.Words, detail: "Search", kind: usedSearches}
		if src.Address != "" {
			item = usedItem{title: cmp.Or(src.Title, withoutScheme(src.Address)), detail: hostOf(src.Address), kind: usedPages, address: src.Address}
		}
		items[len(items)-1-i] = item
	}
	return usedCardOf(items, usedPages, usedSearches)
}

// withoutScheme is an address with its scheme and the two slashes taken off.
func withoutScheme(address string) string {
	_, rest, found := strings.Cut(address, "://")
	if !found {
		return address
	}
	return rest
}

// hostOf is the host of an address, or the address itself when it names none.
func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return withoutScheme(address)
}

// usedCardOf counts items by their kinds, in the order of kinds, and leaves
// out a kind that holds none.
func usedCardOf(items []usedItem, kinds ...*usedKind) usedCard {
	card := usedCard{total: len(items), items: items}
	for _, kind := range kinds {
		n := 0
		for _, it := range items {
			if it.kind == kind {
				n++
			}
		}
		if n > 0 {
			card.kinds = append(card.kinds, usedCount{kind, n})
		}
	}
	return card
}
