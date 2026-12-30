package window

import "github.com/egoist/mygo/ui"

// icon parses the shapes of one icon, drawn on a 16-point grid with a line
// of one weight in the color of the text around it.
func icon(shapes string) *ui.SVG {
	const open = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" ` +
		`stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">`
	return ui.MustParseSVG([]byte(open + shapes + `</svg>`))
}

// The icons of the window. Each is a few strokes, so that it reads at 14
// points and takes the color of its label.
var (
	iconCompose      = icon(`<path d="M13 8.6V12a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 3 12V5a1.5 1.5 0 0 1 1.5-1.5H8"/><path d="m10.4 2.6 3 3-4.9 4.9H5.5v-3z"/>`)
	iconSidebar      = icon(`<rect x="2" y="3" width="12" height="10" rx="2.2"/><path d="M6 3v10"/>`)
	iconOverview     = icon(`<rect x="2" y="3" width="12" height="10" rx="2.2"/><path d="M10 3v10"/>`)
	iconSettings     = icon(`<path d="M2.5 5h6M11.5 5h2M2.5 11h2M7.5 11h6"/><circle cx="10" cy="5" r="1.5"/><circle cx="6" cy="11" r="1.5"/>`)
	iconChevronDown  = icon(`<path d="m4.5 6.5 3.5 3.5 3.5-3.5"/>`)
	iconChevronRight = icon(`<path d="m6.5 4.5 3.5 3.5-3.5 3.5"/>`)
	iconChevronUp    = icon(`<path d="m4.5 9.5 3.5-3.5 3.5 3.5"/>`)
	iconArrowUp      = icon(`<path d="M8 12.5v-9M4.5 7 8 3.5 11.5 7"/>`)
	iconExpand       = icon(`<path d="M9.5 2.5h4v4M13.5 2.5 9 7M6.5 13.5h-4v-4M2.5 13.5 7 9"/>`)
	iconCollapse     = icon(`<path d="M13.5 7H9V2.5M9 7l4.5-4.5M2.5 9H7v4.5M7 9l-4.5 4.5"/>`)
	iconStop         = icon(`<rect x="4.5" y="4.5" width="7" height="7" rx="1.6" fill="currentColor" stroke="none"/>`)
	iconClose        = icon(`<path d="m4.5 4.5 7 7M11.5 4.5l-7 7"/>`)
	iconFolder       = icon(`<path d="M2.5 5A1.5 1.5 0 0 1 4 3.5h2.4l1.4 1.6H12A1.5 1.5 0 0 1 13.5 6.6V11A1.5 1.5 0 0 1 12 12.5H4A1.5 1.5 0 0 1 2.5 11z"/>`)
	// iconNoFolder is the folder in dashes: a conversation that works in none.
	iconNoFolder  = icon(`<path stroke-dasharray="2.2 1.9" d="M2.5 5A1.5 1.5 0 0 1 4 3.5h2.4l1.4 1.6H12A1.5 1.5 0 0 1 13.5 6.6V11A1.5 1.5 0 0 1 12 12.5H4A1.5 1.5 0 0 1 2.5 11z"/>`)
	iconWorkspace = icon(`<g fill="currentColor" stroke="none"><rect x="2.3" y="2.3" width="5.1" height="5.1" rx="1.4"/><rect x="8.6" y="2.3" width="5.1" height="5.1" rx="1.4"/><rect x="2.3" y="8.6" width="5.1" height="5.1" rx="1.4"/><rect x="8.6" y="8.6" width="5.1" height="5.1" rx="1.4"/></g>`)
	iconDone      = icon(`<circle cx="8" cy="8" r="5.6"/><path d="m5.6 8.2 1.7 1.7 3.2-3.5"/>`)
	iconNow       = icon(`<circle cx="8" cy="8" r="5.6"/><circle cx="8" cy="8" r="2.3" fill="currentColor" stroke="none"/>`)
	iconTodo      = icon(`<circle cx="8" cy="8" r="5.6"/>`)
	iconAlert     = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M8 5.2v3.3M8 10.9v.1"/>`)
	iconSearch    = icon(`<circle cx="7" cy="7" r="4.3"/><path d="m10.3 10.3 3 3"/>`)
	iconCheck     = icon(`<path d="m3.5 8.5 3 3 6-6.5"/>`)
	iconChat      = icon(`<path d="M3 4.5A1.5 1.5 0 0 1 4.5 3h7A1.5 1.5 0 0 1 13 4.5v5a1.5 1.5 0 0 1-1.5 1.5h-4l-3 2.5V11A1.5 1.5 0 0 1 3 9.5z"/>`)
	iconYou       = icon(`<circle cx="8" cy="5.6" r="2.4"/><path d="M3.6 13.2c.6-2.4 2.3-3.7 4.4-3.7s3.8 1.3 4.4 3.7"/>`)
	iconSort      = icon(`<path d="M5 3v10M2.8 10.8 5 13l2.2-2.2M11 13V3M8.8 5.2 11 3l2.2 2.2"/>`)
	iconReconnect = icon(`<path d="M3.2 7.2A5 5 0 0 1 12 4.8M12.8 3.2v2.2h-2.2"/><path d="M12.8 8.8A5 5 0 0 1 4 11.2M3.2 12.8v-2.2h2.2"/>`)
	iconDropped   = icon(`<path d="M5.6 3.5 2.8 6.3l2.8 2.8"/><path d="M3 6.3h6.6a3.3 3.3 0 1 1 0 6.6H6.2"/>`)
	iconQueue     = icon(`<path d="M2.6 4.8 4.9 7.1 2.6 9.4M7.4 4.6h6M7.4 8h6M3.2 11.4h10.2"/>`)
)

// The icons of what a menu does to a thing, some of which stand on cards and
// pages too.
var (
	iconTrash     = icon(`<path d="M2.5 4.5h11M6 4V2.6h4V4M4 4.5l.7 8c.1.7.5 1 1.2 1h4.2c.7 0 1.1-.3 1.2-1l.7-8M6.7 7.3l.2 3.8M9.3 7.3l-.2 3.8"/>`)
	iconExport    = icon(`<path d="M8 10V2.3m-3 3 3-3 3 3M3 8.5v3.3c0 1 .6 1.5 1.5 1.5h7c.9 0 1.5-.5 1.5-1.5V8.5"/>`)
	iconLayers    = icon(`<path d="M8 2.3 14 5.4 8 8.5 2 5.4zM2.2 8.4 8 11.4l5.8-3M2.2 11.3l5.8 3 5.8-3"/>`)
	iconQuote     = icon(`<path d="M6.2 8.4H2.8V4.5h3.6v3c0 2.6-.8 3.9-3 4.9m9.6-4H9.6V4.5h3.6v3c0 2.6-.8 3.9-3 4.9"/>`)
	iconUnfold    = icon(`<path d="M5 5.3 8 2.4l3 2.9m-6 5.4 3 2.9 3-2.9"/>`)
	iconFold      = icon(`<path d="m5 2.6 3 3 3-3m-6 10.8 3-3 3 3"/>`)
	iconChecklist = icon(`<path d="m2 4.5 1.4 1.4L6 3.3M8.5 4.7H14M2 10.6 3.4 12 6 9.4M8.5 10.8H14"/>`)
	iconLaunch    = icon(`<path d="M8.5 2.5h5v5m0-5-6 6M6 3.5H4c-1 0-1.5.5-1.5 1.5v7c0 1 .5 1.5 1.5 1.5h7c1 0 1.5-.5 1.5-1.5v-2"/>`)
)

// The icons of Settings: of its pages, and of the sections of a page.
var (
	iconModels     = icon(`<path d="M8 2.3 13.2 5.1v5.8L8 13.7 2.8 10.9V5.1z"/><path d="M2.8 5.1 8 7.9l5.2-2.8M8 7.9v5.8"/>`)
	iconCompaction = icon(`<path d="m5 2.8 3 3 3-3M5 13.2l3-3 3 3M3 8h10"/>`)
	iconKey        = icon(`<circle cx="5.4" cy="10.6" r="2.6"/><path d="m7.3 8.7 5.5-5.5M10.9 5.1l1.7 1.7M9.3 6.7l1.3 1.3"/>`)
	iconWindow     = icon(`<path d="M2.4 8h11.2M4.8 5.6 2.4 8l2.4 2.4M11.2 5.6 13.6 8l-2.4 2.4"/>`)
	iconTheme      = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M8 2.4a5.6 5.6 0 0 1 0 11.2z" fill="currentColor" stroke="none"/>`)
	iconKeys       = icon(`<rect x="1.9" y="4" width="12.2" height="8.6" rx="2"/><path d="M4.9 7h.01M8 7h.01M11.1 7h.01M5.6 9.9h4.8"/>`)
	iconAbout      = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M8 7.3v3.5M8 5.2h.01"/>`)
)
