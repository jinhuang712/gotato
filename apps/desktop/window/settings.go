package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The sizes of the Settings view, in points.
const (
	// settingsNav is the width of the list of pages, and settingsPad the
	// room around a page.
	settingsNav = 220
	settingsPad = 28
	// settingsWidth is the widest a page gets.
	settingsWidth = 680
	// factName is the width of a fact's name, and factRow the height of a
	// fact with one line.
	factName = 170
	factRow  = 34
	// pageTitle is the size of a page's title.
	pageTitle = 18
)

// settingsPages are the pages of the Settings view, in order.
var settingsPages = []string{"Models & Providers", "Rules & Instructions", "Skills", "Daemon & Storage", "Appearance & Shortcuts"}

// shortcuts are the keys the window takes, with what each does.
var shortcuts = [][2]string{
	{"Enter", "Send, or queue a Steer while a Run goes"},
	{"Shift Enter", "New line"},
	{"Command Enter", "Queue a FollowUp"},
	{"Option .", "Interrupt with the message"},
	{"Escape", "Close a panel, else stop the Run"},
	{"Command N", "New conversation"},
	{"Command \\", "Toggle the sidebar"},
	{"Command I", "Toggle Overview"},
	{"Command ,", "Settings"},
}

// settings builds the Settings view: the list of pages and the page that is
// open. Every page shows what the Daemon reads from disk; the files are
// edited on disk, and a change counts at the next Run.
func (a *App) settings(c *ui.Context) {
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(settingsNav).Shrink(0).Padding(sidePad).Gap(1).Children(func() {
			for i, name := range settingsPages {
				a.settingsTab(c, i, name)
			}
		})
		ui.Scroll(c).Grow(1).MinWidth(0).Children(func() {
			ui.Column(c).MaxWidth(settingsWidth).Padding(sidePad, settingsPad, settingsPad, settingsPad).Gap(gapLoose * 2).Children(func() {
				ui.Text(c, settingsPages[a.settingsPage]).FontSize(pageTitle).FontWeight(weightMedium)
				ui.Text(c, "Configuration lives in files. An edit counts at the next Run and never changes a Run in flight.").
					FontSize(sizeCaption).TextColor(a.look.text2).Padding(gapLoose, blockPad).Radius(radiusControl).Background(a.look.fill)
				a.settingsPageBody(c)
			})
		})
	})
}

// settingsTab builds one entry of the list of pages.
func (a *App) settingsTab(c *ui.Context, i int, name string) {
	tab := ui.ButtonBase(c.Key(name)).Height(rowHeight).PaddingX(rowPad).Radius(radiusControl).FontSize(sizeUI).TextColor(a.look.text2)
	switch {
	case i == a.settingsPage:
		tab.Background(a.look.fill2).TextColor(a.look.text)
	case tab.Hovered():
		tab.Background(a.look.fill)
	}
	tab.Children(func() { ui.Text(c, name).SingleLine().FillWidth() })
	if tab.Clicked() {
		a.settingsPage = i
	}
}

// settingsPageBody builds the facts of the page that is open.
func (a *App) settingsPageBody(c *ui.Context) {
	switch a.settingsPage {
	case 0:
		a.facts(c, a.modelFacts())
	case 1:
		a.facts(c, a.ruleFacts())
	case 2:
		a.facts(c, a.skillFacts())
	case 3:
		a.facts(c, a.daemonFacts())
	default:
		a.facts(c, append([][2]string{{"Theme", "Follows the system's light or dark appearance"}}, shortcuts...))
	}
}

// facts builds a list of named facts, one to a row, with a line between
// rows.
func (a *App) facts(c *ui.Context, rows [][2]string) {
	ui.Column(c).Children(func() {
		for _, row := range rows {
			ui.Box(c).Height(1).Background(a.look.line)
			ui.Row(c).MinHeight(factRow).PaddingY(gapLoose).Gap(gapLoose).AlignItems(ui.Start).Children(func() {
				ui.Text(c, row[0]).FontSize(sizeUI).TextColor(a.look.muted).Width(factName).Shrink(0)
				ui.Text(c, row[1]).Selectable().FontSize(sizeUI).LineHeight(lineHeight).Grow(1).MinWidth(0)
			})
		}
		ui.Box(c).Height(1).Background(a.look.line)
	})
}

// modelFacts says which models answer and how they are reached.
func (a *App) modelFacts() [][2]string {
	key := "Set"
	if !a.catalog.KeySet {
		key = "Not set. Put ANTHROPIC_API_KEY=... in ~/.config/gotato/env"
	}
	models := make([]string, len(a.catalog.Models))
	for i, m := range a.catalog.Models {
		models[i] = fmt.Sprintf("%s, %s tokens", m.ID, thousands(m.WindowTokens))
	}
	return [][2]string{
		{"API key", key},
		{"Endpoint", a.catalog.Endpoint},
		{"Default model", a.catalog.DefaultModel + " · " + a.catalog.DefaultEffort},
		{"Models", strings.Join(models, "\n")},
		{"Efforts", strings.Join(a.catalog.Efforts, ", ")},
	}
}

// ruleFacts lists the rule files every request of this folder carries.
func (a *App) ruleFacts() [][2]string {
	rows := [][2]string{{"Folder", a.short(a.catalog.Workspace)}}
	for _, r := range a.catalog.Rules {
		rows = append(rows, [2]string{title(r.Layer), fmt.Sprintf("%s\n%s", a.short(r.Path), bytesOf(r.Bytes))})
	}
	if len(a.catalog.Rules) == 0 {
		rows = append(rows, [2]string{"Rules", "None. Add AGENTS.md to the folder, or to ~/.config/gotato for every folder."})
	}
	for _, p := range a.catalog.Problems {
		rows = append(rows, [2]string{"Problem", p})
	}
	return rows
}

// skillFacts lists the skills the model can load in this folder.
func (a *App) skillFacts() [][2]string {
	if len(a.catalog.Skills) == 0 {
		return [][2]string{{"Skills", "None. Add <name>/SKILL.md under .gotato/skills in the folder, or under ~/.config/gotato/skills."}}
	}
	rows := make([][2]string, len(a.catalog.Skills))
	for i, s := range a.catalog.Skills {
		rows[i] = [2]string{s.Name, fmt.Sprintf("%s\n%s, %s", s.Description, title(s.Layer), a.short(s.Path))}
	}
	return rows
}

// daemonFacts says how the Daemon stands and where it keeps its files.
func (a *App) daemonFacts() [][2]string {
	leases := a.status.Leases
	return [][2]string{
		{"Process", fmt.Sprintf("%d, version %s", a.status.PID, a.status.Version)},
		{"Socket", a.short(a.status.Socket)},
		{"Sessions", a.short(a.status.DataDir)},
		{"Configuration", a.short(a.status.GlobalDir)},
		{"Leases", fmt.Sprintf("%d windows, %d Runs, %d background tasks", leases.Clients, leases.Runs, leases.Tasks)},
		{"Ends", "By itself, once no window, Run or background task holds it"},
	}
}

// title writes a layer's name with a capital.
func title(layer string) string {
	if layer == "" {
		return layer
	}
	return strings.ToUpper(layer[:1]) + layer[1:]
}

// kibibyte is the count of bytes a size is written in past it.
const kibibyte = 1024

// bytesOf writes a size in bytes in a few characters.
func bytesOf(n int) string {
	if n < kibibyte {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/kibibyte)
}
