package window

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of a run of work, in points.
const (
	// workGap is the room between two lines of work.
	workGap = 2
	// The live header and the end of a fold use the same hairline.
	partedTall = 1
	partedOver = 2 * workGap
)

// work builds the run of work of the row key, which row reads as it is now.
// While it goes, a line at the top says the Run goes on and every line
// shows under it. Once it is over that line says how long it took and the
// work folds under it, at every detail level, and a click unfolds its
// lines. The cards of its sub-agents never fold: each stays where it stands. A
// thought alone shows as its own line. The lines fold away as the
// work ends, rather than vanish. The rules the reply was given stand at the
// other end of that line. A hairline parts the work from the reply under it.
func (a *App) work(v *streamView, key string, row func() streamRow) {
	ui.Show(func() bool { return row().folds() }, func() {
		a.workFold(v, key, row)
	}, func() {
		if ui.Untrack(row).kind == rowRules {
			a.besideRules(row, func() {})
		} else if lines := ui.Untrack(row).work; len(lines) > 0 {
			a.thought(v, lines[0], key, row)
		}
	})
	ui.Show(func() bool { return row().parted }, func() {
		ui.Box().Key("parted").Style(style.Height(partedTall), style.Margin(partedOver, 0, 0, 0), style.Background(colors.line))
	})
}

// workFold builds a run of work as a fold: open while it goes, and as the
// person left it once it is over.
func (a *App) workFold(v *streamView, key string, row func() streamRow) {
	cv := v.cv
	live := func() bool { return row().live }
	open := func() bool { return (live() && !a.rolls(cv, key)) || cv.open.Has(key) }
	// The rule of a compaction right under the header parts them already.
	ruled := func() bool { return a.compactionUnder(cv, key, row().work) }
	cv.foldAround(key, open, func(shown *ui.Animated) {
		ui.Show(live, func() {
			// Draw inside the header so the rule takes no height from the conversation.
			ui.Column().Style(style.Height(toolRow), style.BorderWidth(0, 0, partedTall, 0), style.BorderColor(colors.line), style.When(ruled, style.BorderColor(style.Transparent))).Children(func() {
				a.workingLine(v, key, row, shown)
			})
		}, func() {
			a.besideRules(row, func() { workedLine(cv, key, row, shown) })
		})
		a.briefLine(v, key, row)
		a.stretches(v, key, row, shown)
	})
}

// stretch is a part of a run of work that folds, or that stays.
type stretch struct {
	at    int
	items []*timeline.Item
	// stays says the items are the cards of sub-agents.
	stays bool
}

// key names a stretch by its place, which stays as the work goes on, and by its kind.
func (st stretch) key() string { return strconv.Itoa(st.at) + strconv.FormatBool(st.stays) }

// room is the room over a stretch: under the line of the work, or under the
// stretch before it.
func (st stretch) room() style.Attr {
	if st.at == 0 {
		return style.Padding(gapTight, 0, 0, 0)
	}
	return style.Padding(workGap, 0, 0, 0)
}

// stretchesOf parts work where the lines of it end and the cards of its sub-agents
// begin, and where those end.
func stretchesOf(work []*timeline.Item, spawned delegations) []stretch {
	var all []stretch
	for i, it := range work {
		stays := false
		if it.Kind == timeline.ItemTool {
			_, stays = spawned(it.Tool)
		}
		if n := len(all) - 1; n >= 0 && all[n].stays == stays {
			all[n].items = work[i-len(all[n].items) : i+1]
			continue
		}
		all = append(all, stretch{at: len(all), items: work[i : i+1], stays: stays})
	}
	return all
}

// stretches builds the lines of the work of the row key, which fold as far as shown
// says, and among them the cards of its sub-agents, which stay.
func (a *App) stretches(v *streamView, key string, row func() streamRow, shown *ui.Animated) {
	all := ui.NewMemoFunc(func() []stretch { return stretchesOf(row().work, v.cv.spawned) }, func(was, now []stretch) bool {
		return slices.EqualFunc(was, now, func(a, b stretch) bool { return a.stays == b.stays && slices.Equal(a.items, b.items) })
	})
	ui.For(all.Get, stretch.key, func(st stretch) {
		lines := func() {
			ui.Column().Style(style.Gap(workGap)).Children(func() {
				ui.For(func() []*timeline.Item {
					if now := all.Get(); st.at < len(now) {
						return now[st.at].items
					}
					return nil
				}, func(it *timeline.Item) string { return it.ID }, func(it *timeline.Item) { a.workItem(v, key, it) })
			})
		}
		if st.stays {
			ui.Column().Style(st.room()).Children(lines)
			return
		}
		folded(shown, st.room(), lines)
	})
}

// rolls reports whether the work of the row key, while it is live, stands as one
// line that rolls to the newest call: at the brief level, until the person
// unfolds it.
func (a *App) rolls(cv *conversation, key string) bool {
	return a.detail() == detailBrief && !cv.open.Has(key)
}

// workItem builds one line of the work of the row key. What the model said on the
// way stands among the lines with no bar of its own.
func (a *App) workItem(v *streamView, key string, it *timeline.Item) {
	if !isText(it) {
		wrap := ui.Column()
		v.bringFoundItem(wrap, it.ID)
		wrap.Children(func() { a.item(v, it, markAt{row: key, item: it.ID}) })
		return
	}
	ui.Column().Style(style.Padding(gapTight, 0)).Children(func() { a.reply(v, it) })
}

// workedLine builds the one line that work which is over folds to, with a
// chevron that turns as far as shown says the lines are open. A click opens
// or closes them. Work that is nothing but the cards of sub-agents has no lines.
func workedLine(cv *conversation, key string, row func() streamRow, shown *ui.Animated) {
	open := func() bool { return cv.open.Has(key) }
	hides := func() bool {
		return slices.ContainsFunc(stretchesOf(row().work, cv.spawned), func(st stretch) bool { return !st.stays })
	}
	line := ui.ButtonBase().Key("worked").Disabled(func() bool { return !hides() }).Style(style.AlignSelf(style.Start), style.Height(toolRow), style.Gap(gapTight), style.FontSize(sizeUI),
		style.TextColor(colors.muted), style.When(open, style.TextColor(colors.text2)), style.Hover(style.TextColor(colors.text2)))
	line.Children(func() {
		ui.Text(func() string { return workedLabel(row()) }).Style(style.SingleLine(true))
		ui.Show(hides, func() { foldChevron(shown) })
	})
	line.OnClick(func() {
		cv.toggle(key)
	})
}

// workedLabel is the one line that work which is over folds to.
func workedLabel(r streamRow) string {
	label := "Worked"
	if !r.until.IsZero() {
		if took := seconds(r.until.Sub(r.began())); took != "" {
			label += " for " + took
		}
	}
	return label
}

// workingLine builds the line over live work. At the brief level it carries
// the chevron of the line the work folds to once it is over, and a click
// unfolds every line of the work or folds them back to one. Its mark stands last,
// so that nothing before it shifts as the mark comes and goes.
func (a *App) workingLine(v *streamView, key string, row func() streamRow, shown *ui.Animated) {
	cv := v.cv
	mark := func() { headerMark(v, key) }
	ui.Show(func() bool { return a.detail() == detailBrief }, func() {
		line := ui.ButtonBase().Key("working").Style(style.AlignSelf(style.Start), style.Gap(gapTight), style.TextColor(colors.muted),
			style.Hover(style.TextColor(colors.text2)))
		line.Children(func() {
			a.working(cv, row)
			foldChevron(shown)
			mark()
		})
		line.OnClick(func() {
			cv.toggle(key)
		})
	}, func() {
		ui.Row().Style(style.Gap(gapLoose)).Children(func() {
			a.working(cv, row)
			mark()
		})
	})
}

// doing is the word for what the Run in flight does. A compaction says so on a
// line of its own, under the words of a Run that works.
func (cv *conversation) doing() string {
	if cv.stopping() {
		return wordStopping
	}
	doing := cv.run().Activity
	if doing == timeline.ActivityCompacting {
		return wordWorking
	}
	return workWord(doing)
}

// working keeps the elapsed time beside the status. It measures the whole
// Run, including time spent compacting or waiting for the provider, and work with
// sub-agents from the question on, also while they alone work.
func (a *App) working(cv *conversation, row func() streamRow) {
	status := cv.doing
	started := func() time.Time {
		if since := row().since; !since.IsZero() {
			return since
		}
		return cv.run().StartedAt
	}
	text := style.Of(style.FontSize(sizeUI), style.TextColor(colors.text2), style.SingleLine(true))
	ui.Row().Style(style.Height(toolRow), style.Gap(2*workGap)).Children(func() {
		ui.Text(status).Style(text, style.NoShrink(true))
		ui.Show(func() bool { return !started().IsZero() }, func() {
			elapsed := a.now.ticking(started)
			working := func() bool { return status() == wordWorking }
			ui.Text(func() string {
				duration := cmp.Or(elapsed(), "0s")
				if working() {
					return "for " + duration
				}
				return "· " + duration
			}).Style(text, style.FontFeatures("tnum"), style.When(func() bool { return !working() }, style.TextColor(colors.muted)))
		})
	})
}
