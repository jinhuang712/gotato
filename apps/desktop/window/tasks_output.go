package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The measures of a task's output, in points.
const (
	// outputPitch is the height of a line, outputShown how many lines an open
	// task of the list shows, and outputPad the room over and under them.
	outputPitch = 21
	outputShown = 5
	outputPad   = 10
	// panelHead is the height of the first line of the full log.
	panelHead = 52
)

// outputFont is the look of a line of output.
var outputFont = s.Of(s.Font("monospace"), s.FontSize(sizeCaption), s.SingleLine(true))

// followingIcon marks an output that is followed.
var followingIcon = icon(`<path d="M8 2.8v7M5 7l3 3 3-3M3.5 13h9"/>`)

// outputPlace is where an output is scrolled to: at its end, which it follows,
// or y under the line that was its first one then.
type outputPlace struct {
	atEnd bool
	x, y  float32
	first int
}

// firstRow is the number of the first line, or 0 with none.
func firstRow(rows []outputRow) int {
	if len(rows) == 0 {
		return 0
	}
	return rows[0].no
}

// outputList is the lines of an output, and where they are scrolled to.
type outputList struct {
	*ui.ListElement[outputRow, int]
	at *ui.ScrollState
}

// output builds the lines of an output, which follow its end until the person
// scrolls away from it. place says where they start, and is kept as they scroll.
func (v *tasksView) output(key logKey, place *outputPlace) outputList {
	a, log := v.a, v.log(key)
	column := ui.ShapeText("0", outputFont, 0).Width
	list := ui.List(func() []outputRow { return log.Get().rows }, func(r outputRow) int { return r.no }, func(r outputRow, _ ui.ListRow) {
		ui.Row().Style(s.Height(outputPitch), s.Padding(0, outputInset)).Children(func() {
			ui.Text(r.text).Selectable().Style(outputFont, s.TextColor(a.look.text), s.NoShrink(true))
		})
	}).RowHeight(outputPitch).RowWidth(func() float64 { return float64(float32(log.Get().columns)*column + 2*outputInset) })
	list.Label("Output").FollowEnd()
	return outputList{list, keepOutput(list, place, log)}
}

// keepOutput starts an output where the person left it, and keeps where it is
// scrolled to from then on.
func keepOutput(list *ui.ListElement[outputRow, int], place *outputPlace, log *ui.Signal[logShown]) *ui.ScrollState {
	at := ui.NewScrollState()
	if !place.atEnd {
		// [IMPORTANT] a list that follows its end shows its end in its first layout, over the place it is given, unless it is held.
		list.HoldPlace()
		// Lines that were dropped since took their height with them.
		gone := firstRow(log.Peek().rows) - place.first
		at.ScrollTo(place.x, max(0, place.y-float32(gone)*outputPitch))
	}
	list.TrackScroll(at)
	ui.Watch(func() ui.Point { return ui.Point{X: at.X(), Y: at.Y()} }, func(now, _ ui.Point) {
		place.x, place.y, place.first = now.X, now.Y, firstRow(log.Peek().rows)
	})
	seen := false
	ui.Watch(list.AtEnd, func(end, _ bool) {
		// [IMPORTANT] a list says it is not at its end before its first layout, which must not count as the place the person left.
		if end || seen {
			place.atEnd = end
		}
		seen = seen || end
	})
	return at
}

// noOutput says over the lines of an output that there are none.
func (v *tasksView) noOutput(key logKey) {
	log := v.log(key)
	ui.Show(func() bool { now := log.Get(); return now.read && len(now.rows) == 0 }, func() {
		v.a.labelOf(func() string { return v.noneYet(key.id) }).Style(s.Position(s.Absolute), s.Top(outputPad), s.Left(outputInset), s.LineHeight(float32(outputPitch)/sizeCaption))
	})
}

// strays reports whether the output is scrolled away from its end.
func (o outputList) strays() bool { return o.at.MaxY()-o.at.Y() >= 1 }

// latest builds the way back to the end of an output that the person scrolled
// away from.
func (v *tasksView) latest(key string, list outputList) {
	ui.Show(func() bool { return list.strays() }, func() {
		v.a.textButton(key, "Latest", iconDown, nil).Style(s.FontSize(sizeCaption)).OnClick(func() { list.FollowEnd() })
	})
}

// fullLog builds the page of one task: what it is and how it stands, and its
// output in the rest of the height.
func (v *tasksView) fullLog(id string) {
	a, c := v.a, ui.Current()
	task := ui.NewMemo(func() contract.TaskInfo { t, _ := v.task(id); return t })
	ui.Column().Style(inspectionColumn, s.MaxWidth(fullLogWidth), s.Padding(contextGap-gapLoose-gapTight, contextPad, contextPad, contextPad), s.Grow(1), s.MinHeight(0)).Children(func() {
		a.textButton("tasks-back", tasksPageTitle, contextBack, nil).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 0, -padControl), s.NoShrink(true)).OnClick(func() { v.dismiss() })
		ui.DynamicOn(task.Get, func(t contract.TaskInfo) {
			ui.Row().Style(s.Height(controlHeight), s.Gap(gapLoose), s.NoShrink(true), s.Margin(gapTight, 0, 0, 0)).Children(func() {
				ui.Text(func() string { return v.nameOf(t) }).Tooltip(t.Command).Style(s.FontSize(contextHeadingSize), s.FontWeight(weightBold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				a.iconButton("copy-command", iconCopy, "Copy command").OnClick(func() { c.WriteClipboard(t.Command) })
				if t.Running {
					v.stop(t.ID)
				}
			})
			v.facts(t)
		})
		v.panel(task)
	})
}

// facts builds the line under the name of a task: its state, its time and
// its command.
func (v *tasksView) facts(t contract.TaskInfo) {
	a, state := v.a, taskStateOf(t)
	ink := a.taskCard.taskInks()[state]
	fact := func(text func() string) ui.Element {
		return ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	}
	ui.Row().Style(s.Gap(2*gapLoose), s.NoShrink(true), s.Margin(-gapTight, 0, gapLoose, 0)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.NoShrink(true)).Children(func() {
			a.mark(taskIcons[state], ink, iconSize)
			fact(func() string { return capitalized(taskWords[state]) }).Style(s.TextColor(ink))
		})
		fact(a.taskCard.taskTime(t))
		fact(func() string { return t.Command }).Tooltip(t.Command).Style(s.Font("monospace"), s.FontSize(sizeCode), s.MinWidth(0), s.Shrink(1), s.NoShrink(false))
	})
}

// panel builds the output of the full log under a line that says whether it is
// followed.
func (v *tasksView) panel(task *ui.Memo[contract.TaskInfo]) {
	a, key := v.a, logKey{task.Peek().ID, true}
	log := v.log(key)
	a.block().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		var list outputList
		head := ui.Row().Style(s.Height(panelHead), s.NoShrink(true), s.Padding(0, taskPad-padControl, 0, taskPad), s.Gap(gapTight))
		ui.Show(func() bool { return log.Get().cut }, func() {
			a.label("Earlier output is not shown").Style(s.Padding(0, outputInset+gapTight/2, gapTight, outputInset), s.NoShrink(true))
		})
		list = v.output(key, &v.fullPlace)
		list.Style(s.Grow(1), s.MinHeight(0), s.Margin(0, 0, outputPad, 0))
		fadeMore(list.Element, list.at, edgeFade)
		head.Children(func() {
			a.mark(iconToolBash, a.look.text2, iconSize)
			ui.Text("Output").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true))
			ui.Spacer()
			v.latest("latest-full", list)
			ui.Row().Style(s.Gap(gapTight), s.Padding(0, padControl, 0, 0)).Children(func() {
				ui.Show(func() bool { return !list.strays() || log.Get().problem != "" }, func() {
					ui.DynamicOn(task.Get, func(t contract.TaskInfo) { v.pursuit(t, key) })
				})
			})
		})
		ui.Show(func() bool { now := log.Get(); return now.read && len(now.rows) == 0 }, func() {
			a.label("No output yet").Style(s.Position(s.Absolute), s.Top(panelHead), s.Left(taskPad))
		})
	})
}

// pursuit says that the full log is followed, or how it ended.
func (v *tasksView) pursuit(t contract.TaskInfo, key logKey) {
	a, log := v.a, v.log(key)
	ui.DynamicOn(func() bool { return t.Running && log.Get().problem == "" }, func(following bool) {
		if !following {
			v.ending(t, key)
			return
		}
		a.mark(followingIcon, a.look.ok, iconSize-1)
		ui.Text("Following").Style(s.FontSize(sizeUI), s.TextColor(a.look.ok), s.SingleLine(true))
	})
}
