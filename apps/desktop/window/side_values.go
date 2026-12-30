package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A card has one status mark and up to five figures. Keep these comparable
// so a stream of reply deltas does not redraw an unchanged card.
type sideValues struct {
	items   [5]sideValue
	n       int
	created time.Time
}

// sidePart is how a value stands in its row: what it says, and the icons before
// it.
type sidePart struct{ kind, icons sideDetail }

type sideValue struct {
	sidePart

	text  string
	at    time.Time
	share float64
}

// with is the value that says a detail, and none when no value does. Two dates
// that read the same are one value.
func (v *sideValues) with(detail sideDetail) sideValue {
	for _, value := range v.items[:v.n] {
		if value.kind&detail != 0 {
			return value
		}
	}
	return sideValue{}
}

func (v *sideValues) add(kind sideDetail, value sideValue) {
	value.sidePart = sidePart{kind: kind, icons: kind}
	v.items[v.n] = value
	v.n++
}

func (c cardSource) values(size string) sideValues {
	var v sideValues
	if c.details&showElapsed != 0 && c.state == cardRunning && c.session.Pause != contract.PausePaused && !c.live.since.IsZero() {
		v.add(showElapsed, sideValue{text: runDuration(c.now.Sub(c.live.since)), at: c.live.since.In(c.now.Location())})
	}
	v.date(c, size, showUpdated, c.session.UpdatedAt)
	v.date(c, size, showCreated, c.session.CreatedAt)
	v.bareUpdate(size)
	if c.details&showExchanges != 0 && c.known {
		v.add(showExchanges, sideValue{text: grouped(c.exchanges)})
	}
	if c.details&showContext != 0 && c.share > 0 {
		v.add(showContext, sideValue{text: shareText(c.share), share: c.share})
	}
	return v
}

// bareUpdate takes the icon from a last update that is the only time a card
// shows. It is called with the times alone, and a card of the smallest size shows
// one value.
func (v *sideValues) bareUpdate(size string) {
	if first := &v.items[0]; first.kind == showUpdated && (v.n == 1 || size == sideMinimal) {
		first.icons = 0
	}
}

// Dates that would read the same share one label and keep both times on hover. A
// running time comes first and hides the last update, so the created date stays
// apart from it.
func (v *sideValues) date(c cardSource, size string, kind sideDetail, at time.Time) {
	if c.details&kind == 0 || at.IsZero() {
		return
	}
	at = at.In(c.now.Location())
	label := sideDate(at, c.now, size)
	if first := &v.items[0]; size != sideMinimal && kind == showCreated && first.kind == showUpdated && first.text == label {
		v.created = at
		first.sidePart = sidePart{kind: showUpdated | showCreated, icons: showUpdated | showCreated}
		return
	}
	v.add(kind, sideValue{text: label, at: at})
}

func sideDate(at, now time.Time, size string) string {
	if daysAgo(at, now) == 0 {
		if now.Sub(at) < time.Minute {
			return "now"
		}
		return at.Format(minuteLayout)
	}
	if size == sideMinimal {
		return at.Format(dayLayout)
	}
	return at.Format(yearLayout)
}

func runDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "<1 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", d/time.Minute)
	default:
		return fmt.Sprintf("%d hr %02d min", d/time.Hour, d%time.Hour/time.Minute)
	}
}

func (v sideValue) tip(created time.Time) string {
	stamp := func(at time.Time) string {
		return at.Format("Mon, Jan 2, 2006, 15:04")
	}
	switch v.kind {
	case showElapsed:
		return "Running for " + v.text + " · Started " + stamp(v.at)
	case showCreated:
		return "Created " + stamp(v.at)
	case showUpdated:
		return "Last updated " + stamp(v.at)
	case showCreated | showUpdated:
		return "Last updated " + stamp(v.at) + "\nCreated " + stamp(created)
	case showExchanges:
		if v.text == "1" {
			return "1 exchange"
		}
		return v.text + " exchanges"
	case showContext:
		return v.text + " of context used"
	}
	return ""
}

func (f cardFacts) tip() string {
	lines := []string{f.title}
	if f.status.name != "" {
		lines = append(lines, f.status.name)
	}
	if f.activity != "" {
		lines = append(lines, f.activity)
	}
	if f.steps.all > 0 {
		lines = append(lines, stepsSaid(f.steps))
	}
	for _, v := range f.values.items[:f.values.n] {
		lines = append(lines, v.tip(f.values.created))
	}
	return strings.Join(lines, "\n")
}

// The live mark and unread marks also drive group counts. Keeping a result
// after it was read changes the icon alone, never its priority or tint.
var iconSidePaused = icon(`<circle cx="8" cy="8" r="5.6"/><path d="M6.5 6v4m3-4v4"/>`)

func (c cardSource) statusMark() sign {
	if c.state == cardRunning && c.session.Pause == contract.PausePaused {
		return sign{"Paused", iconSidePaused, colors.running}
	}
	if c.state != cardIdle {
		return cardSigns[c.state].sign
	}
	if c.details&showStatus == 0 || c.session.Last == nil {
		return sign{}
	}
	if c.session.Last.Status == string(core.RunStatusCanceled) {
		return sign{"Stopped", iconHalted, colors.muted}
	}
	state := resultState(c.session.Last.Status)
	mark := cardSigns[state].sign
	if mark.mark == nil {
		return sign{}
	}
	if state == cardDone {
		mark.name = "Last run completed"
	} else {
		mark.name = "Last run failed"
	}
	mark.ink = colors.muted
	return mark
}
