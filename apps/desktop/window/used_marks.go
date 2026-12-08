package window

import "github.com/egoist/mygo/ui"

// usedMarks are the icons of the kinds of what a conversation used: a kind of
// file, a skill, a web page and a search.
var usedMarks = map[string]*ui.SVG{
	fileDocuments:   icon(`<path d="M4.2 2.5h4.6l3 3v6.8a1.2 1.2 0 0 1-1.2 1.2H4.2A1.2 1.2 0 0 1 3 12.3V3.7a1.2 1.2 0 0 1 1.2-1.2z"/><path d="M8.6 2.7v3h3"/>`),
	fileSheets:      icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M2.5 6.5h11M2.5 9.8h11M6.5 6.5V13"/>`),
	fileImages:      icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><circle cx="5.9" cy="6.3" r="1"/><path d="m3 11.5 3-2.8 2 1.7 2.5-2.6 2.8 2.7"/>`),
	fileCode:        icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M6.6 6.2 5 8l1.6 1.8M9.4 6.2 11 8 9.4 9.8"/>`),
	fileOther:       icon(`<rect x="2.5" y="3" width="11" height="10" rx="1.8"/><path d="M5.4 8h.1M8 8h.1M10.6 8h.1"/>`),
	extensionSkills: icon(`<path d="M8 2.2 9.5 6.5 13.8 8 9.5 9.5 8 13.8 6.5 9.5 2.2 8 6.5 6.5z"/>`),
	sourcePages:     icon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8M8 2.4c1.6 1.5 2.4 3.4 2.4 5.6S9.6 12.1 8 13.6C6.4 12.1 5.6 10.2 5.6 8S6.4 3.9 8 2.4z"/>`),
	sourceSearches:  icon(`<circle cx="7" cy="7" r="4.3"/><path d="m10.3 10.3 3 3"/>`),
}
