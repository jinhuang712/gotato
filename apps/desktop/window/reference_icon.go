package window

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// shieldFrame is the shield of the technologies of the web, and sheetFrame the
// frame of a file that is known by a few letters. thin draws what stands inside.
const (
	shieldFrame = `<path d="M2.7 2h10.6l-1 10.3L8 14l-4.3-1.7z"/>`
	sheetFrame  = `<rect x="1.4" y="3.2" width="13.2" height="9.6" rx="2"/>`
	thin        = `<path stroke-width="1.25" d="`
)

// The icons of the files a message names, beside those of the tools.
var (
	iconHTML     = icon(shieldFrame + thin + `M10.6 5H5.5l.2 2.6h4.6l-.3 2.9-2 .7-2-.7-.1-.9"/>`)
	iconCSS      = icon(shieldFrame + thin + `M5.4 5h5.2l-.5 5.5-2.1.7-2.1-.7-.1-.9M10.3 7.6H6"/>`)
	iconMarkdown = icon(sheetFrame + thin + `M3.8 10V6.1l1.9 2.2 1.9-2.2V10M11.1 6.1V10M9.5 8.5l1.6 1.6 1.6-1.6"/>`)
	iconJS       = icon(sheetFrame + thin + `M6 6v3.2c0 .7-.4 1-1 1s-1-.3-1.1-.8M11.6 6.7c-.3-.5-.8-.7-1.4-.7-.8 0-1.3.4-1.3 1 0 1.4 2.8.7 2.8 2.2 0 .6-.6 1-1.4 1-.7 0-1.3-.3-1.6-.8"/>`)
	iconTS       = icon(sheetFrame + thin + `M3.8 6h3.4M5.5 6v4.1M11.9 6.7c-.3-.5-.8-.7-1.4-.7-.8 0-1.3.4-1.3 1 0 1.4 2.8.7 2.8 2.2 0 .6-.6 1-1.4 1-.7 0-1.3-.3-1.6-.8"/>`)
	iconGo       = icon(sheetFrame + thin + `M7.2 6.7C6.8 6.2 6.3 6 5.7 6c-1.1 0-1.9.9-1.9 2s.8 2.1 1.9 2.1c1 0 1.6-.6 1.6-1.6H5.9"/><ellipse stroke-width="1.25" cx="10.6" cy="8.05" rx="1.7" ry="2.05"/>`)
	iconCode     = icon(`<path d="M5.4 4.6 2 8l3.4 3.4M10.6 4.6 14 8l-3.4 3.4M9.2 3.2 6.8 12.8"/>`)
	iconData     = icon(`<path d="M6.2 2.8H5.4c-1 0-1.6.6-1.6 1.6v1.8c0 1-.5 1.6-1.4 1.8.9.2 1.4.8 1.4 1.8v1.8c0 1 .6 1.6 1.6 1.6h.8M9.8 2.8h.8c1 0 1.6.6 1.6 1.6v1.8c0 1 .5 1.6 1.4 1.8-.9.2-1.4.8-1.4 1.8v1.8c0 1-.6 1.6-1.6 1.6h-.8"/>`)
)

// referenceIcons are the icons of files by their ending. A file with an ending of
// no other kind that fileKinds knows is code.
var referenceIcons = map[string]*ui.SVG{
	".html": iconHTML, ".htm": iconHTML, ".css": iconCSS, ".scss": iconCSS, ".md": iconMarkdown, ".markdown": iconMarkdown, ".mdx": iconMarkdown,
	".js": iconJS, ".jsx": iconJS, ".mjs": iconJS, ".cjs": iconJS, ".ts": iconTS, ".tsx": iconTS, ".go": iconGo,
	".json": iconData, ".jsonl": iconData, ".yaml": iconData, ".yml": iconData, ".toml": iconData, ".xml": iconData,
	".sh": iconToolBash, ".bash": iconToolBash, ".zsh": iconToolBash, ".svg": iconToolView, ".pdf": iconToolRead, ".csv": iconToolRead, ".txt": iconToolRead,
}

// referenceIcon is the icon of a file as a message and the composer name it.
func referenceIcon(f handed) *ui.SVG {
	ending := strings.ToLower(filepath.Ext(f.Path))
	mark, known := referenceIcons[ending]
	switch {
	case f.Kind() == contract.AttachedFolder:
		return iconFolder
	case f.Kind() == contract.AttachedImage || contract.IsImage(f.Path):
		return iconToolView
	case known:
		return mark
	case fileKinds[ending] != "" || slices.Contains([]string{".h", ".hpp", ".m", ".mm", ".lua", ".vue", ".svelte", ".zig", ".dart", ".scala"}, ending):
		return iconCode
	}
	return iconFile
}

// icon is the icon of what a reference names.
func (r reference) icon() *ui.SVG {
	if r.url != "" {
		return iconToolPage
	}
	return referenceIcon(r.file)
}
