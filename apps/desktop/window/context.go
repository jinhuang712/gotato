package window

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	contextPad          = 28
	contextGap          = 34
	contextBar          = 10
	swatchSize          = 8
	contextColumns      = 710
	contextRowHeight    = 35
	contextRowGap       = 9
	contextInset        = 7
	contextMaxWidth     = 950
	contextHeadingSize  = 14
	contextHeaderHeight = 51
	contextMarkSize     = 16
	contextNumberWidth  = 56
	contextReveal       = 20
	contextFromOpacity  = 0.3
	contextColumnGap    = 46
)

// showsContext reports whether an inspection is open over the conversation.
func (a *App) showsContext() bool {
	return a.inspection.Get().card != "" && !a.settingsShown.Get() && a.conv() != nil
}

const usageTarget = "usage"

type inspectionTarget struct {
	card string
	item string
}

func (a *App) openContextAt(item string) {
	a.openInspection(inspectionTarget{card: cardContext, item: item})
}

func (a *App) openInspection(target inspectionTarget) {
	if a.convs[a.selected.Peek()] == nil {
		return
	}
	a.inspection.Set(target)
	a.settingsShown.Set(false)
	a.closeWorkspace()
	a.closeSearch()
}

func (a *App) collapseInspection() {
	a.inspection.Set(inspectionTarget{})
}

// ToggleContext opens Context from the conversation or another card.
// Invoking it again returns to the conversation.
func (a *App) ToggleContext() {
	if a.inspection.Peek().card == cardContext {
		a.collapseInspection()
		return
	}
	a.openContextAt("")
}

func (a *App) inspectionBusy(cv *conversation) bool {
	return a.sessionRunning(cv.id) || cv.history.compacting
}

func (a *App) contextKeys() {
	a.keys["context"].bind(a.ToggleContext)
}

// contextOf is the Context of the conversation's last request. What reads
// it runs again only when the Context changes, not on every Event.
func contextOf(cv *conversation) *ui.Memo[timeline.Context] {
	return ui.NewMemo(func() timeline.Context { return cv.state().Context() })
}

// factLine builds one line of the facts of the Context, which shows while
// text says something.
func (a *App) factLine(text func() string) {
	line := ui.NewMemo(text)
	ui.Show(func() bool { return line.Get() != "" }, func() {
		ui.Text(line).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.SingleLine(true))
	})
}

// cell builds one right-aligned number of a fixed width.
func (a *App) cell(text string, width float32, color s.Color) ui.Element {
	return ui.Text(text).Style(s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(sizeUI), s.FontFeatures("tnum"), s.TextColor(color), s.SingleLine(true))
}

var (
	contextMotion = s.Of(
		s.Enter(s.X(contextReveal), s.Opacity(contextFromOpacity)),
		s.Exit(s.X(contextReveal), s.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: foldMotion, ExitDuration: panelExitTime, Opacity: true, Pose: true}),
	)
	contextEye  = icon(`<path d="M1.4 8C3 5 5.2 3.2 8 3.2S13 5 14.6 8C13 11 10.8 12.8 8 12.8S3 11 1.4 8z"/><circle cx="8" cy="8" r="2.1"/>`)
	contextBack = icon(`<path d="M10 3 5 8l5 5"/>`)
)

// chartView is an expanded card with its own state, as those made of charts.
type chartView interface {
	// page builds the view under the header, and notesButton its button there.
	page()
	notesButton()
	// dismiss closes what stands open in the view. It reports false when
	// nothing does.
	dismiss() bool
}

// chartView is the view of a card that has its own state, nil for another card.
func (a *App) chartView(cv *conversation, card string) chartView {
	switch card {
	case cardCost:
		return a.newCostView(cv)
	case cardCache:
		return a.newCacheView()
	case cardSpeed:
		return a.newSpeedView()
	case cardProgress:
		return a.newProgressView()
	case cardTasks:
		return a.newTasksView(cv)
	}
	return nil
}

// contextView occupies the conversation and Overview. The conversation stays
// mounted underneath, retaining its draft, selection and scroll position.
func (a *App) contextView(cv *conversation, target inspectionTarget) {
	preview := ui.NewSignal(false)
	charts := a.chartView(cv, target.card)
	a.keys["escape"].bind(func() {
		if preview.Peek() {
			preview.Set(false)
			return
		}
		if charts == nil || !charts.dismiss() {
			a.collapseInspection()
		}
	})
	if _, known := a.sizeOf(a.model()); target.card == cardContext && !known && a.sizes.asks == 0 && a.cfg.Backend != nil {
		a.readSizes(a.cfg.Backend.SoftCeilings)
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(contextInset), s.Background(a.look.fill)).Children(func() {
		ui.Column().Key("context-window").Style(contextMotion, s.Grow(1), s.MinHeight(0), s.Background(a.look.canvas), s.Radius(radiusComposer), s.Overflow(s.Clip)).Children(func() {
			a.inspectionHeader(preview, target.card, cv, charts)
			switch {
			case target.card == cardContext:
				a.contextProfile(cv, preview, target.item)
			case charts != nil:
				charts.page()
			default:
				a.expandedCard(cv, target.card)
			}
		})
	})
}

func (a *App) contextProfile(cv *conversation, preview *ui.Signal[bool], target string) {
	ui.Show(preview.Get, func() {
		a.inspectionPage(func() {
			ui.Show(cv.read.Get, func() {
				ui.Show(func() bool { return a.inspectionBusy(cv) }, func() {
					a.label("Preview available when the task finishes.")
				}, func() { a.followMessages(cv) })
			}, func() { a.label("Loading conversation") })
		})
	})
	ui.ScrollView().Hidden(preview.Get).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		panel := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(contextMaxWidth), s.Margin(0, s.AutoMargin), s.Padding(contextGap, contextPad, contextPad, contextPad), s.Gap(contextGap))
		width := panel.Size()
		panel.Children(func() {
			ctx := contextOf(cv)
			limits := ui.NewMemo(a.contextLimits)
			rows := &inspectionRows{open: make(map[string]*ui.Signal[bool]), target: target}
			if target != "" {
				rows.row("history").Set(true)
				rows.row(target).Set(true)
			}
			a.capacity(ctx, limits, rows)
			a.contextColumns(cv, ctx, limits, rows, func() bool { return width.Get().Width >= contextColumns })
		})
	})
}

func (a *App) inspectionHeader(preview *ui.Signal[bool], card string, cv *conversation, charts chartView) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().DragWindow().Style(s.Height(contextHeaderHeight), s.NoShrink(true), s.Gap(gapLoose), s.Dynamic(func() s.Attr {
		left := float32(contextPad - gapTight)
		if !a.sideShown() {
			left += bar.Get().Left
		}
		return s.Padding(0, contextPad/2, 0, left)
	})).Children(func() {
		ui.Show(preview.Get, func() {
			a.textButton("context-back", messagesTitle, contextBack, nil).Label(messagesTitle).OnClick(func() { preview.Set(false) })
		}, func() {
			title, mark := "Usage", usageMark
			if card != usageTarget {
				face := a.face(cv, a.prefs.Peek().card(card))
				title, mark = cmp.Or(face.pageTitle, face.title), cardIcon(card)
			}
			a.mark(mark, a.look.text, contextMarkSize+1)
			contextHeading(title)
			a.labelOf(a.title).Style(s.MinWidth(0), s.Margin(0, 0, 0, gapTight))
		})
		ui.Spacer()
		if card == cardContext {
			ui.Show(func() bool { return !preview.Get() }, func() {
				a.textButton("context-messages", "Preview", contextEye, nil).Label(messagesTitle).Tooltip(messagesTitle).OnClick(func() { preview.Set(true) })
			})
		}
		if charts != nil {
			charts.notesButton()
		}
		switch card {
		case cardContext, usageTarget, cardCost, cardCache, cardSpeed:
			a.iconButton("copy-context", iconCopy, "Copy report as JSON").OnClick(func() { c.WriteClipboard(a.contextJSON(cv)) })
		}
		a.iconButton("collapse-context", iconCollapse, "Collapse to card").OnClick(a.collapseInspection)
	})
}

func (a *App) expandedCard(cv *conversation, card string) {
	if card == usageTarget {
		a.wideInspection(func() { a.usageSection(cv) })
		return
	}
	details := a.face(cv, a.prefs.Peek().card(card)).details
	switch card {
	case cardMCP:
		details()
	case cardFiles:
		ui.Column().Style(inspectionColumn, s.When(a.hasDiffs, s.MaxWidth(contextMaxWidth)), s.Grow(1), s.MinHeight(0)).Children(details)
	default:
		// The lists own their scroll position and fill the available height.
		ui.Column().Style(inspectionColumn, s.Grow(1), s.MinHeight(0)).Children(details)
	}
}

func (a *App) wideInspection(contents func()) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(inspectionColumn, s.MaxWidth(contextMaxWidth)).Children(contents)
	})
}

var inspectionColumn = s.Of(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(contextGap, contextPad, contextPad, contextPad), s.Gap(gapLoose))

func (a *App) inspectionPage(contents func()) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(inspectionColumn).Children(contents)
	})
}

func contextHeading(title string) {
	ui.Text(title).Style(s.FontSize(contextHeadingSize), s.FontWeight(weightBold), s.SingleLine(true), s.NoShrink(true))
}

func contextHead(title string, right func()) {
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, gapTight, 0)).Children(func() {
		contextHeading(title)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

func (a *App) contextColumns(cv *conversation, ctx ui.Reader[timeline.Context], limits ui.Reader[contextLimits], rows *inspectionRows, wide func() bool) {
	ui.DynamicOn(wide, func(columns bool) {
		left := func() { a.breakdown(cv, ctx, rows) }
		below := func() { a.compactionPanel(cv, limits, rows) }
		right := func() { a.segmentPanel(cv, ctx, rows) }
		if !columns {
			left()
			right()
			below()
			return
		}
		col := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(contextGap))
		ui.Row().Style(s.Gap(contextColumnGap), s.Align(s.Start)).Children(func() {
			ui.Column().Style(col).Children(func() { left(); below() })
			ui.Column().Style(col).Children(right)
		})
	})
}

// inspectionRows keeps disclosures while the two columns reflow or a
// request arrives. The initial jump from the conversation is consumed once.
type inspectionRows struct {
	open   map[string]*ui.Signal[bool]
	target string
}

func (r *inspectionRows) row(key string) *ui.Signal[bool] {
	if r.open[key] == nil {
		r.open[key] = ui.NewSignal(false)
	}
	return r.open[key]
}

// inspectionRow keeps the chevron and numeric columns in place when open.
func (a *App) inspectionRow(key, title string, open *ui.Signal[bool], line, body func()) ui.Element {
	row := a.messageToggle(key, title, open).Style(s.Height(contextRowHeight), s.Padding(0, contextInset), s.Margin(0, -contextInset), s.Gap(contextRowGap))
	row.Children(func() {
		line()
		a.messageChevron(open)
	})
	ui.Show(open.Get, func() {
		a.block().Style(s.Radius(radiusControl), s.Padding(cardPadY, cardPadX), s.Margin(gapTight/2, 0, contextInset, 0), s.Gap(gapTight)).Children(body)
	})
	return row
}

func inspectionName(name string) ui.Element {
	return ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.SingleLine(true))
}
