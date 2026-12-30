package window

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Workspace colors sit between the two window backgrounds. The last color
// of each palette is an accent used on just one tile.
var workspacePalettes = [...][5]string{
	{"#168d91", "#3096af", "#15895e", "#508bce", "#b77d28"},
	{"#bb6453", "#ca7540", "#ba5966", "#aa8129", "#9e679e"},
	{"#8e65bf", "#b474a2", "#7070c0", "#ce6884", "#498fc0"},
	{"#398959", "#789040", "#159875", "#a88522", "#419497"},
	{"#637cc5", "#927ebf", "#177fb3", "#7d6ac6", "#c56b92"},
	{"#1c8bb9", "#6289c2", "#008590", "#4577c8", "#c0773c"},
	{"#b7617b", "#ae74a6", "#bd5a54", "#987aca", "#b77b46"},
	{"#268868", "#5b9560", "#17848d", "#389596", "#8084b4"},
	{"#b3753d", "#c47350", "#c15e6e", "#ad802a", "#469592"},
}

// workspaceTiles shuffles a palette by the permanent ID. Renaming, sorting
// and reopening the Workspace leave its mark alone.
func workspaceTiles(id string) [9]string {
	seed := sha256.Sum256([]byte(id))
	p := workspacePalettes[int(seed[0])%len(workspacePalettes)]
	tiles := [9]string{p[0], p[0], p[1], p[1], p[2], p[2], p[3], p[3], p[4]}
	for i := range tiles {
		j := int(seed[i+1]) % (i + 1)
		tiles[i], tiles[j] = tiles[j], tiles[i]
	}
	return tiles
}

// A new Workspace has no identity yet, so its menu action is monochrome.
var iconWorkspace = workspaceGrid("")

// A 14pt sidebar mark at 2x has 6px tiles with 2px gutters.
func workspaceGrid(id string) *ui.SVG {
	const columns, inset, step = 3, 3, 8
	var svg strings.Builder
	svg.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 28 28">`)
	for i, fill := range workspaceTiles(id) {
		if id == "" {
			fill = "currentColor"
		}
		x, y := inset+step*(i%columns), inset+step*(i/columns)
		fmt.Fprintf(&svg, `<rect x="%d" y="%d" width="6" height="6" rx="1.5" fill="%s"/>`, x, y, fill)
	}
	svg.WriteString("</svg>")
	return ui.MustParseSVG([]byte(svg.String()))
}

// workspaceMarks keeps the same parsed image for every appearance of an ID
// in a window, including when a picker compares its rows by value.
type workspaceMarks map[string]*ui.SVG

func (m workspaceMarks) forID(id string) symbol {
	if m[id] == nil {
		m[id] = workspaceGrid(id)
	}
	return symbol{svg: m[id], colored: true}
}
