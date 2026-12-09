package window

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The words a size is written in, when it is the default with no size.
const (
	sizeNearlyFull = "Nearly full"
	sizeDefault    = "Default"
)

// suggestGap is the room between the icon of a suggested size and its
// figure, in points.
const suggestGap = 3

// sizeOf is the size past which a model's conversations compact, as the
// Daemon last said, and whether it said one. A binding that calls it
// follows the sizes.
func (a *App) sizeOf(id string) (contract.SoftCeiling, bool) {
	for _, size := range a.sizes.now.Get().Models {
		if size.Model == id {
			return size, true
		}
	}
	return contract.SoftCeiling{}, false
}

// sizeCell builds where a model's conversations compact: the size the
// person stated in the color of text, or the default muted; a box to type
// one in while lit says the row is under the pointer or typed in, which
// typing follows; and the size suggested, which a click takes.
func (a *App) sizeCell(id, name string, lit func() bool, typing *ui.Signal[bool]) {
	size := func() contract.SoftCeiling { v, _ := a.sizeOf(id); return v }
	known := func() bool { _, ok := a.sizeOf(id); return ok }
	ui.Show(known, func() {
		ui.Show(lit, func() { a.sizeBox(id, name, size, typing) }, func() {
			ui.Row().Style(s.Width(sizeBoxWidth), s.Height(sizeBoxHeight), s.Padding(0, sizeBoxPad, 0, sizeBoxPad), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return sizeWords(size()) }).
					Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.SingleLine(true), s.TextColor(a.look.muted), s.When(func() bool { return size().Stated }, s.TextColor(a.look.text)))
			})
		})
		ui.Show(func() bool { return size().Suggested != nil }, func() { a.suggestButton(id, size) })
	})
}

// sizeBox builds the box a model's size is typed in: the stated size, or
// the default as its placeholder. Enter or leaving the box states what it
// holds, and an empty box gives the model its default back.
func (a *App) sizeBox(id, name string, size func() contract.SoftCeiling, typing *ui.Signal[bool]) {
	first := ui.Untrack(size)
	draft := ui.NewSignal(statedWords(first))
	sent := draft.Peek()
	commit := func() {
		text := strings.TrimSpace(draft.Peek())
		if text == sent {
			return
		}
		tokens, ok := parseSize(text)
		if !ok {
			a.sizes.problem.Set("Type a size such as 250k or 1M")
			return
		}
		sent = text
		a.setSize(id, tokens)
	}
	in := ui.TextInputBase(draft).Placeholder(func() string { return defaultWords(size()) })
	in.OnSubmit(commit)
	in.Key("size-"+id).Label("Compacted past, for "+name).
		Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.Width(sizeBoxWidth), s.Height(sizeBoxHeight), s.Padding(0, sizeBoxPad, 0, sizeBoxPad),
			s.Radius(radiusControl-2), s.Background(a.look.canvas), s.PlaceholderColor(a.look.muted), s.NoShrink(true),
			s.Focused(s.Shadow(s.BoxShadow{Spread: sizeRing, Color: a.look.line2}))).
		OnFocus(func(on bool) {
			typing.Set(on)
			if !on {
				commit()
			}
		})
}

// suggestButton builds the size suggested for a model, in green, which a
// click states.
func (a *App) suggestButton(id string, size func() contract.SoftCeiling) {
	tokens := func() int {
		if c := size().Suggested; c != nil {
			return c.Tokens
		}
		return 0
	}
	tip := func() string {
		c := size().Suggested
		if c == nil {
			return ""
		}
		return fmt.Sprintf("Use %s: cost %s, time %s, compactions %s", thousands(c.Tokens), changeOf(-c.CostLess), changeOf(c.TimeMore), changeOf(c.CompactionsMore))
	}
	ui.ButtonBase().Key("suggested-"+id).Label(tip).Tooltip(tip).OnClick(func() { a.setSize(id, tokens()) }).
		Style(s.Height(suggestHeight), s.Padding(0, makeDefaultPad, 0, tagPad), s.Radius(radiusControl-2), s.Background(a.look.okSoft), s.NoShrink(true)).
		Children(func() {
			ui.Row().Style(s.Gap(suggestGap), s.Align(s.Center)).Children(func() {
				ui.Icon(iconAgent).Style(s.Width(suggestIcon), s.Height(suggestIcon), s.TextColor(a.look.ok))
				ui.Text(func() string { return thousands(tokens()) }).Style(s.FontSize(sizeCaption), s.TextColor(a.look.ok), s.FontFeatures("tnum"), s.SingleLine(true))
			})
		})
}

// sizeWords writes where a model's conversations compact: past a size, or
// only when the window is nearly full.
func sizeWords(size contract.SoftCeiling) string {
	if size.Tokens > 0 {
		return thousands(size.Tokens)
	}
	return sizeNearlyFull
}

// statedWords is what the box of a size holds as it opens: the size the
// person stated, or nothing.
func statedWords(size contract.SoftCeiling) string {
	if size.Stated {
		return sizeWords(size)
	}
	return ""
}

// defaultWords is the placeholder of the box of a size: the default, which
// the size in force is while the person states none.
func defaultWords(size contract.SoftCeiling) string {
	if size.Stated {
		return sizeDefault
	}
	return sizeWords(size)
}

// parseSize reads a size as a person types it, such as 250k, 1.5M or
// 250000, and an empty one as 0, the default. It is false for anything else.
func parseSize(text string) (int, bool) {
	t := strings.ToLower(strings.TrimSpace(text))
	if t == "" || t == strings.ToLower(sizeNearlyFull) || t == strings.ToLower(sizeDefault) {
		return 0, true
	}
	t = strings.NewReplacer(",", "", "_", "", " ", "").Replace(t)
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
