package window

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The words a size is written in, when it is the default with no size.
const (
	ceilingNearlyFull = "Nearly full"
	ceilingDefault    = "Default"
)

// noSize is what the page says of a text that is no size.
const noSize = "Type a size such as 250k or 1M"

// sizeCell builds where a model's conversations compact: the size the
// person stated in the color of text, or the default muted; a box to type
// one in while lit says the row is under the pointer or typed in, which
// typing follows; and the size suggested, which a click takes.
func (m *modelsView) sizeCell(id, name string, lit func() bool, typing *ui.Signal[bool]) {
	a := m.a
	size := func() contract.SoftCeiling { v, _ := a.sizes.of(id); return v }
	known := func() bool { _, ok := a.sizes.of(id); return ok }
	ui.Show(known, func() {
		ui.Show(lit, func() { m.sizeBox(id, name, size, typing) }, func() {
			ui.Row().Style(s.Width(sizeBoxWidth), s.Height(sizeBoxHeight), s.Padding(0, sizeBoxPad, 0, sizeBoxPad), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return sizeWords(size()) }).
					Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(colors.muted), s.When(func() bool { return size().Stated }, s.TextColor(colors.text)))
			})
		})
		ui.Show(func() bool { return size().Suggested != nil }, func() { m.suggestButton(id, size) })
	})
}

// sizeBox builds the box a model's size is typed in: the stated size, or
// the default as its placeholder. Enter or leaving the box states what it
// holds, and an empty box gives the model its default back. While it holds the
// size in force it follows that, as one is stated beside it or refused.
func (m *modelsView) sizeBox(id, name string, size func() contract.SoftCeiling, typing *ui.Signal[bool]) {
	draft := ui.NewSignal(statedWords(ui.Untrack(size)))
	ui.Watch(size, func(now, before contract.SoftCeiling) {
		if saysSize(draft.Peek(), before) {
			draft.Set(statedWords(now))
		}
	})
	commit := func() { m.commitSize(id, draft, ui.Untrack(size)) }
	in := ui.TextInputBase(draft).Placeholder(func() string { return defaultWords(size()) })
	in.OnSubmit(commit)
	in.Key("size-"+id).Label("Compacted past, for "+name).
		Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.Width(sizeBoxWidth), s.Height(sizeBoxHeight), s.Padding(0, sizeBoxPad, 0, sizeBoxPad),
			s.Radius(radiusControl-2), s.Background(colors.canvas), s.PlaceholderColor(colors.muted), s.NoShrink(true),
			s.Focused(s.Shadow(s.BoxShadow{Spread: sizeRing, Color: colors.line2}))).
		OnFocus(func(on bool) {
			typing.Set(on)
			if !on {
				commit()
			}
		})
}

// commitSize states what a size box holds, unless that is the size in force.
func (m *modelsView) commitSize(id string, draft *ui.Signal[string], now contract.SoftCeiling) {
	if saysSize(draft.Peek(), now) {
		draft.Set(statedWords(now))
		if m.form.problem.Peek() == noSize {
			m.form.asks()
		}
		return
	}
	tokens, ok := parseSize(draft.Peek())
	if !ok {
		m.mistyped(noSize)
		return
	}
	m.setSize(id, tokens)
}

// setSize states the size of a model, and says on the page why it was refused.
func (m *modelsView) setSize(id string, tokens int) {
	m.a.sizes.set(id, tokens, m.told(sizeFailed, "", func() {}))
}

// suggestButton builds the size suggested for a model, in green, which a
// click states.
func (m *modelsView) suggestButton(id string, size func() contract.SoftCeiling) {
	tokens := func() int {
		if c := size().Suggested; c != nil {
			return c.Tokens
		}
		return 0
	}
	words := func() tipWords {
		c := size().Suggested
		if c == nil {
			return tipWords{}
		}
		return tipWords{lead: "Use " + thousands(c.Tokens), values: []tipValue{{"Cost", changeOf(-c.CostLess)}, {"Time", changeOf(c.TimeMore)}, {"Compactions", changeOf(c.CompactionsMore)}}}
	}
	tellValues(ui.ButtonBase().Key("suggested-"+id).Label(func() string { return words().String() }), words).OnClick(func() { m.setSize(id, tokens()) }).
		Style(s.Height(suggestHeight), s.Padding(0, tagPad), s.Radius(radiusControl-2), s.Background(colors.okSoft), s.Align(s.Center), s.NoShrink(true)).
		Children(func() {
			ui.Text(func() string { return thousands(tokens()) }).Style(s.FontSize(sizeCaption), s.TextColor(colors.ok), s.FontFeatures("tnum"), s.SingleLine(true))
		})
}

// sizeWords writes where a model's conversations compact: past a size, or
// only when the window is nearly full.
func sizeWords(size contract.SoftCeiling) string {
	if size.Tokens > 0 {
		return thousands(size.Tokens)
	}
	return ceilingNearlyFull
}

// statedWords is what the box of a size holds as it opens: the size the
// person stated, or nothing.
func statedWords(size contract.SoftCeiling) string {
	if size.Stated {
		return sizeWords(size)
	}
	return ""
}

// saysSize reports whether text, as a person types it, says the size they
// stated, or the default as they stated none.
func saysSize(text string, size contract.SoftCeiling) bool {
	if size.Stated && size.Tokens == 0 {
		// Their file turns the size off, which no number that parseSize reads says.
		return strings.TrimSpace(text) == ceilingNearlyFull
	}
	tokens, ok := parseSize(text)
	return ok && tokens == statedTokens(size)
}

// statedTokens is the size the person stated, and 0 for none, which is the
// default.
func statedTokens(size contract.SoftCeiling) int {
	if size.Stated {
		return size.Tokens
	}
	return 0
}

// defaultWords is the placeholder of the box of a size: the default, which
// the size in force is while the person states none.
func defaultWords(size contract.SoftCeiling) string {
	if size.Stated {
		return ceilingDefault
	}
	return sizeWords(size)
}

// parseSize reads a size as a person types it, such as 250k, 1.5M or
// 250000, and an empty one as 0, the default. It is false for anything else.
func parseSize(text string) (int, bool) {
	t := strings.TrimSpace(text)
	if t == "" || strings.EqualFold(t, ceilingNearlyFull) || strings.EqualFold(t, ceilingDefault) {
		return 0, true
	}
	t = strings.NewReplacer(",", "", "_", "", " ", "").Replace(strings.ToLower(t))
	unit := 1.0
	switch {
	case strings.HasSuffix(t, "k"):
		unit, t = thousand, strings.TrimSuffix(t, "k")
	case strings.HasSuffix(t, "m"):
		unit, t = million, strings.TrimSuffix(t, "m")
	}
	v, err := strconv.ParseFloat(t, 64)
	n := math.Round(v * unit)
	if err != nil || math.IsNaN(n) || n < 1 || n > math.MaxInt32 {
		return 0, false
	}
	return int(n), true
}
