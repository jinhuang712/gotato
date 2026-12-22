package window

import (
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The icons of the tools. They are drawn as the icons of icons.go are, and
// each stands for one action: a command run, a file read, written or edited,
// an image looked at, the web searched, a page of it read, a skill loaded. A
// suggested rule has the icon of a rule.
var (
	iconToolBash  = icon(`<path d="m2.8 4.2 3.8 3.8-3.8 3.8M8.2 12h5"/>`)
	iconToolRead  = icon(`<path d="M4.5 2.5h5l3 3v7a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1z"/><path d="M9.5 2.5v3h3M6 8.5h4M6 11h4"/>`)
	iconToolWrite = icon(`<path d="M4.5 2.5h5l3 3v7a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-9a1 1 0 0 1 1-1z"/><path d="M9.5 2.5v3h3M8 7.6v4M6 9.6h4"/>`)
	iconToolEdit  = icon(`<path d="m10.4 2.9 2.7 2.7-7.3 7.3H3.1v-2.7z"/><path d="m8.9 4.4 2.7 2.7"/>`)
	iconToolView  = icon(`<rect x="2.5" y="3" width="11" height="10" rx="2"/><circle cx="6" cy="6.6" r="1"/><path d="m3 11.6 3.2-3 2.3 2.2 1.8-1.7 2.9 2.7"/>`)
	iconToolWeb   = icon(`<circle cx="7" cy="7" r="4.2"/><path d="m10.2 10.2 3.3 3.3"/>`)
	iconToolPage  = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.4 8h11.2M8 2.4c1.7 1.5 2.6 3.4 2.6 5.6s-.9 4.1-2.6 5.6C6.3 12.1 5.4 10.2 5.4 8S6.3 3.9 8 2.4z"/>`)
	iconToolSkill = icon(`<path d="M8 4.2C6.7 3.3 5 3 2.8 3v8.6c2.2 0 3.9.3 5.2 1.2 1.3-.9 3-1.2 5.2-1.2V3C11 3 9.3 3.3 8 4.2zM8 4.2v8.6"/>`)
	iconToolOther = icon(`<path d="M6 2.5v3M10 2.5v3M4.5 5.5h7v2.2a3.5 3.5 0 0 1-7 0zM8 11.2v2.3"/>`)
)

// toolIcons are the icons that stand in for the verb of a tool's line. A
// tool with no entry shows iconToolOther and its ID.
var toolIcons = map[string]*ui.SVG{
	contract.ToolBash:      iconToolBash,
	contract.ToolRead:      iconToolRead,
	contract.ToolWrite:     iconToolWrite,
	contract.ToolEdit:      iconToolEdit,
	contract.ToolView:      iconToolView,
	contract.ToolWebSearch: iconToolWeb,
	contract.ToolWebFetch:  iconToolPage,
	contract.ToolLoadSkill: iconToolSkill,
	contract.ToolRemember:  iconRule,
}
