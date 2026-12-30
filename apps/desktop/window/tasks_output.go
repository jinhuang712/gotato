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

// iconFollow marks an output that is followed.
var iconFollow = icon(`<path d="M8 2.8v7M5 7l3 3 3-3M3.5 13h9"/>`)

// outputPlace is where an output is scrolled to.
type outputPlace struct {
	// atEnd says it is at its end, which it follows. The rest counts only while
	// it is not.
	atEnd bool
	// x and y are how far it is scrolled, and first the number of the line that
	// was its first one then.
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
	log := v.log(key)
	column := ui.ShapeText("0", outputFont, 0).Width
	list := ui.List(func() []outputRow { return log.Get().rows }, func(r outputRow) int { return r.no }, func(r outputRow, _ ui.ListRow) {
		ui.Row().Style(s.Height(outputPitch), s.Padding(0, outputInset)).Children(func() {
			ui.Text(r.text).Selectable().Style(outputFont, s.TextColor(colors.text), s.NoShrink(true))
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
		// Lines that were dropped since took their height with them.
		gone := firstRow(log.Peek().rows) - place.first
		at.ScrollTo(place.x, max(0, place.y-float32(gone)*outputPitch))
	}
	keepPlace(list, at, &place.atEnd)
	ui.Watch(func() ui.Point { return ui.Point{X: at.X(), Y: at.Y()} }, func(now, _ ui.Point) {
		place.x, place.y, place.first = now.X, now.Y, firstRow(log.Peek().rows)
	})
	return at
}

// noOutput says over the lines of an output that there are none, top and left
// from the corner of the box it stands in.
func (v *tasksView) noOutput(key logKey, top, left float32) {
	log := v.log(key)
	ui.Show(func() bool { now := log.Get(); return now.read && len(now.rows) == 0 }, func() {
		labelOf(func() string { return v.noneYet(key.id) }).Style(s.Position(s.Absolute), s.Top(top), s.Left(left), s.LineHeight(float32(outputPitch)/sizeCaption))
	})
}

// strays reports whether the output is scrolled away from its end.
func (o outputList) strays() bool { return o.at.MaxY()-o.at.Y() >= 1 }

// latestButton builds the way back to the end of an output that the person scrolled
// away from.
func latestButton(key string, list outputList) {
	ui.Show(list.strays, func() {
		textButton(key, "Latest", iconChevronDown, nil).Style(s.FontSize(sizeCaption)).OnClick(func() { list.FollowEnd() })
	})
}

// fullLog builds the page of one task: what it is and how it stands, and its
// output in the rest of the height.
func (v *tasksView) fullLog(id string) {
	c := ui.Current()
	task := ui.NewMemo(func() contract.TaskInfo { t, _ := v.task(id); return t })
	ui.Column().Style(inspectionColumn, s.MaxWidth(fullLogWidth), s.Padding(inspectionGap-gapLoose-gapTight, inspectionPad, inspectionPad, inspectionPad), s.Grow(1), s.MinHeight(0)).Children(func() {
		textButton("tasks-back", tasksPageTitle, iconChevronBack, nil).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 0, -padControl), s.NoShrink(true)).OnClick(func() { v.dismiss() })
		ui.DynamicOn(task.Get, func(t contract.TaskInfo) {
			ui.Row().Style(s.Height(controlHeight), s.Gap(gapLoose), s.NoShrink(true), s.Margin(gapTight, 0, 0, 0)).Children(func() {
				name := func() string { return v.nameOf(t) }
				title := ui.Text(name).Style(s.FontSize(headingSize), s.FontWeight(weightBold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				tellWhole(title, title, name, t.Command)
				iconButton("copy-command", iconCopy, "Copy command").OnClick(func() { c.WriteClipboard(t.Command) })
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
	fact := func(text func() string) ui.Element {
		return ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	}
	ui.Row().Style(s.Gap(2*gapLoose), s.NoShrink(true), s.Margin(-gapTight, 0, gapLoose, 0)).Children(func() {
		taskStateLine(t)
		fact(v.card.taskTime(t))
		fact(func() string { return t.Command }).TooltipTruncated().Style(s.Font("monospace"), s.FontSize(sizeCode), s.MinWidth(0), s.Shrink(1), s.NoShrink(false))
	})
}

// panel builds the output of the full log under a line that says whether it is
// followed.
func (v *tasksView) panel(task *ui.Memo[contract.TaskInfo]) {
	key := logKey{task.Peek().ID, true}
	log := v.log(key)
	block().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		var list outputList
		head := ui.Row().Style(s.Height(panelHead), s.NoShrink(true), s.Padding(0, taskPad-padControl, 0, taskPad), s.Gap(gapTight))
		ui.Show(func() bool { return log.Get().cut }, func() {
			label("Earlier output is not shown").Style(s.Padding(0, outputInset+gapTight/2, gapTight, outputInset), s.NoShrink(true))
		})
		list = v.output(key, &v.fullPlace)
		list.Style(s.Grow(1), s.MinHeight(0), s.Margin(0, 0, outputPad, 0))
		fadeMore(list.Element, list.at, edgeFade)
		head.Children(func() {
			iconIn(iconToolBash, colors.text2, iconSize)
			ui.Text("Output").Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.SingleLine(true))
			ui.Spacer()
			latestButton("latest-full", list)
			ui.Row().Style(s.Gap(gapTight), s.Padding(0, padControl, 0, 0)).Children(func() {
				ui.Show(func() bool { return !list.strays() || log.Get().problem != readWell }, func() {
					ui.DynamicOn(task.Get, func(t contract.TaskInfo) { v.followNote(t, key) })
				})
			})
		})
		v.noOutput(key, panelHead, taskPad)
	})
}

// followNote says that the full log is followed, or how it ended.
func (v *tasksView) followNote(t contract.TaskInfo, key logKey) {
	log := v.log(key)
	ui.DynamicOn(func() bool { return t.Running && log.Get().problem == readWell }, func(following bool) {
		if !following {
			v.outputNote(t, key)
			return
		}
		iconIn(iconFollow, colors.ok, iconSize-1)
		ui.Text("Following").Style(s.FontSize(sizeUI), s.TextColor(colors.ok), s.SingleLine(true))
	})
}
