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

// usedKind is a kind of what a conversation used, and how many of it.
type usedKind struct {
	Name  string
	Count int
}

// usedItem is one thing a conversation used: Title is the line the card
// shows, Detail the line under it, and Kind the name of its kind. Address is
// the address of a web page, and empty for what is not one.
type usedItem struct {
	Title, Detail, Kind, Address string
}

// usedCard is what the Extensions and Sources cards show: the count of
// what the conversation used, the kinds that hold something with their counts,
// and the items, latest used first. A card with no items, whose Total is 0, is
// not shown.
type usedCard struct {
	Total int
	Kinds []usedKind
	Items []usedItem
}

// The kinds of file, each with an icon of its own.
const (
	fileDocuments = "Documents"
	fileSheets    = "Spreadsheets"
	fileImages    = "Images"
	fileCode      = "Code"
	fileOther     = "Other"
)

// fileKindNames are the kinds of file, in the order an ending is looked up.
var fileKindNames = []string{fileDocuments, fileSheets, fileImages, fileCode, fileOther}

// fileKindEndings are the endings of each kind of file but images, whose
// endings are the ones a file is handed over as an image by (contract.IsImage).
var fileKindEndings = map[string][]string{
	fileDocuments: {".pdf", ".doc", ".docx", ".odt", ".rtf", ".pages", ".ppt", ".pptx", ".odp", ".key", ".txt", ".md", ".markdown"},
	fileSheets:    {".xls", ".xlsx", ".ods", ".numbers", ".csv", ".tsv"},
	fileCode: {
		".go", ".py", ".js", ".mjs", ".cjs", ".ts", ".tsx", ".jsx", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp", ".java", ".kt", ".swift",
		".rb", ".php", ".cs", ".lua", ".sh", ".bash", ".zsh", ".fish", ".sql", ".proto", ".m", ".scala", ".dart", ".zig", ".svg",
		".json", ".jsonc", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".env", ".plist", ".xml", ".html", ".htm", ".css", ".scss",
		".mod", ".sum", ".lock",
	},
}

// codeNames are the files of source that are known by their name, here in
// lower case, and not by their ending.
var codeNames = []string{
	"makefile", "dockerfile", "justfile", "rakefile", "gemfile", "procfile", "cmakelists.txt",
	".gitignore", ".gitattributes", ".editorconfig", ".dockerignore",
}

// fileKindOf is the kind of the file at path, by its ending, case ignored.
func fileKindOf(path string) string {
	ending := strings.ToLower(filepath.Ext(path))
	switch {
	case contract.IsImage(path):
		return fileImages
	case slices.Contains(codeNames, strings.ToLower(filepath.Base(path))):
		return fileCode
	}
	for _, kind := range fileKindNames {
		if slices.Contains(fileKindEndings[kind], ending) {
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
			out = append(out, usedItem{Title: filepath.Base(path), Detail: path, Kind: fileKindOf(path)})
		}
	}
	return out
}

// extensionSkills is the one kind of the Extensions card.
const extensionSkills = "Skills"

// usedExtensions is the Extensions card: the skills a conversation loaded.
func usedExtensions(l timeline.Ledger) usedCard {
	items := make([]usedItem, len(l.Skills))
	for i, skill := range l.Skills {
		items[len(items)-1-i] = usedItem{Title: skill, Detail: "Skill", Kind: extensionSkills}
	}
	return usedCardOf(items, []string{extensionSkills})
}

// The kinds of the Sources card.
const (
	sourcePages    = "Web pages"
	sourceSearches = "Searches"
)

// usedSources is the Sources card: the pages a conversation read and the
// searches it made. A page shows its title, or its address without the
// scheme when it stated none, over its host, and a search its words over
// "Search".
func usedSources(l timeline.Ledger) usedCard {
	items := make([]usedItem, len(l.Sources))
	for i, src := range l.Sources {
		item := usedItem{Title: src.Words, Detail: "Search", Kind: sourceSearches}
		if src.Address != "" {
			item = usedItem{Title: cmp.Or(src.Title, withoutScheme(src.Address)), Detail: hostOf(src.Address), Kind: sourcePages, Address: src.Address}
		}
		items[len(items)-1-i] = item
	}
	return usedCardOf(items, []string{sourcePages, sourceSearches})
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
func usedCardOf(items []usedItem, kinds []string) usedCard {
	card := usedCard{Total: len(items), Items: items}
	for _, name := range kinds {
		n := 0
		for _, it := range items {
			if it.Kind == name {
				n++
			}
		}
		if n > 0 {
			card.Kinds = append(card.Kinds, usedKind{name, n})
		}
	}
	return card
}
