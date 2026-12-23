package window

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// iconLeft is the way to the version before.
var iconLeft = icon(`<path d="m9.5 4.5-3.5 3.5 3.5 3.5"/>`)

// The sizes of the arrows between the versions of a message, in points.
const (
	arrowWidth = 20
	arrowIcon  = 12
)

// shown is the conversation as the window shows it: the version the person
// looks at, or the conversation as it stands, which names no Last. A Run goes
// on in the conversation as it stands, so that one shows while it goes.
func (cv *conversation) shown() timeline.Branch {
	st := cv.state()
	if version := cv.version.Get(); version != "" && !st.Run().Running {
		if branch, other := st.BranchOf(version); other {
			return branch
		}
	}
	return timeline.Branch{Items: st.Items(), Semantic: st.Semantic(), EarlierPlans: st.EarlierPlans()}
}

// elsewhere reports whether the person looks at a version that is not the
// conversation as it stands.
func (cv *conversation) elsewhere() bool { return cv.shown().Last != "" }

// versionBy is the message sent by places after it in its place, or nil.
func (cv *conversation) versionBy(it *timeline.Item, by int) *timeline.Item {
	all := cv.state().Versions(it)
	if at := slices.Index(all, it) + by; at >= 0 && at < len(all) {
		return all[at]
	}
	return nil
}

// versions builds the arrows between the messages that were sent in one
// another's place, which show only where there are several.
func (a *App) versions(cv *conversation, it *timeline.Item) {
	ui.Show(func() bool { return len(cv.state().Versions(it)) > 1 }, func() {
		ui.Row().Style(s.Height(barHeight), s.Margin(barGap, 0, 0, 0)).Children(func() {
			a.versionArrow(cv, it, -1, "Previous version", iconLeft)
			ui.Text(func() string {
				all := cv.state().Versions(it)
				return fmt.Sprintf("%d / %d", slices.Index(all, it)+1, len(all))
			}).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true))
			a.versionArrow(cv, it, 1, "Next version", iconRight)
		})
	})
}

// versionArrow builds the arrow to the version by places away, which is off
// where there is none, and while a Run goes.
func (a *App) versionArrow(cv *conversation, it *timeline.Item, by int, label string, svg *ui.SVG) {
	none := func() bool { return cv.versionBy(it, by) == nil }
	arrow := a.iconButtonOf(label+it.ID, svg, label, barHeight, arrowIcon).Style(s.Width(arrowWidth), s.Radius(radiusControl-2), s.When(none, s.TextColor(a.look.muted)))
	arrow.Disabled(func() bool { return none() || a.convs.running() })
	arrow.Tooltip(func() string {
		if a.convs.running() {
			return "Stop the task first"
		}
		return label
	})
	arrow.OnClick(func() {
		if to := cv.versionBy(it, by); to != nil {
			a.showVersion(cv, it, to)
		}
	})
}

// showVersion shows the conversation as it last stood with the message to in
// place of from, which stays where from is in the view.
func (a *App) showVersion(cv *conversation, from, to *timeline.Item) {
	a.draft.stayHere()
	if !ui.Untrack(cv.elsewhere) {
		cv.stands.leaves()
	}
	cv.stands.keeps(from.ID, to.ID)
	cv.version.Set(to.Message)
	// The button that was pressed went with its message.
	a.draft.focus()
}

// toCurrent shows the open conversation as it stands, where the person left
// it.
func (a *App) toCurrent() {
	cv := a.convs.current()
	if cv == nil {
		return
	}
	a.draft.stayHere()
	cv.stands.returns()
	cv.version.Set("")
	a.draft.focus()
}
