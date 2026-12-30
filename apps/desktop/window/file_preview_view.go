package window

import (
	"context"
	"errors"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// sourceTab is the columns between two tab stops of a source.
const sourceTab = 4

// sourceFont is the look of a line of a source.
var sourceFont = s.Of(s.Font("monospace"), s.FontSize(sizeCode), s.SingleLine(true), s.TabSize(sourceTab))

// fileView is a file that shows over the conversation. It is read as the view opens
// and let go as it closes.
type fileView struct {
	a      *App
	c      *ui.Context
	target *fileTarget
	kind   fileKind
	// name is the file's, and folder where it is.
	name, folder string
	// read is what was read of it, nil until then.
	read *ui.Signal[*fileContent]
	// source shows a page of Markdown as it is written, and actual a picture with
	// each of its pixels as one of the screen. sameSize says both views have the same scale.
	source, actual, sameSize *ui.Signal[bool]
	// place is how far the rendered page is scrolled, while its source shows too.
	place *ui.ScrollState
	// papers are the pages of a PDF, nil until they show.
	papers *ui.Signal[*pdfPages]
	// find is the find field, nil for none.
	find *pageFind
	// lines draws the source, and marked are the lines of it that changed. The page of
	// the files gives both.
	lines  *codeList
	marked func() map[int]bool
}

// page is the page of a view: that of its file, or else of its card.
func (t inspectionTarget) page() cardPage {
	if t.file == nil {
		return pageOf(t.card)
	}
	return cardPage{file: true, view: func(a *App, _ *conversation, _ string) chartView {
		v := a.newFileView(t.file)
		v.find = a.newPageFind(v.hasText)
		return v
	}}
}

// newFileView starts reading a file for the view that is being built.
func (a *App) newFileView(t *fileTarget) *fileView {
	v := &fileView{
		a: a, c: ui.Current(), target: t, kind: kindOfFile(t.handed), read: ui.NewSignal[*fileContent](nil),
		// A line is one of the source, which a rendered page has none of.
		source: ui.NewSignal(t.line > 0), actual: ui.NewSignal(false), sameSize: ui.NewSignal(true), place: ui.NewScrollState(), papers: ui.NewSignal[*pdfPages](nil),
	}
	v.name, v.folder = a.titleOf(t.handed)
	if t.problem != nil {
		v.read.Set(&fileContent{problem: t.problem})
		return v
	}
	ctx, cancel := context.WithCancel(a.daemon.ctx)
	ui.OnCleanup(cancel)
	draw := a.cfg.Preview
	go func() {
		got := readFile(ctx, t.handed, draw)
		a.daemon.post(func() {
			// [CONTRACT] a view that closed takes nothing with it: neither its file nor the pane that shows now.
			if ctx.Err() != nil {
				return
			}
			if errors.Is(got.problem, errFileFolder) {
				a.panes.close()
				a.handOver(t.handed)
				return
			}
			v.read.Set(got)
		})
	}()
	return v
}

// dismiss lets Escape leave the file at once.
//
// [CONTRACT] an Escape that is held past the menu it dismissed must not close the file too.
func (v *fileView) dismiss() bool { return v.c.ShortcutRepeated() || v.find.dismiss() }

// hasText reports whether the file shows as a text.
func (v *fileView) hasText() bool { got := v.read.Get(); return got != nil && len(got.lines) > 0 }

// heading names the file in place of a card's title.
func (v *fileView) heading(func()) {
	iconIn(referenceIcon(v.target.handed), colors.text, contextMarkSize+1)
	ui.Text(v.name).Tooltip(v.a.short(v.target.Path)).Style(s.FontSize(headingSize), s.FontWeight(weightBold), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
	if v.folder != "" {
		label(v.folder).Style(s.MinWidth(0), s.Shrink(folderYields), s.Margin(0, 0, 0, gapTight)).TruncateMiddle()
	}
}

// folderYields is how much sooner a folder is cut than the name beside it.
const folderYields = 8

// previewButton builds what the header offers once the file is read: the other way to look
// at it, or the app that shows more of it: the browser for HTML, which the window does not
// run, and the system's choice for a document.
func (v *fileView) previewButton() {
	ui.DynamicOn(v.read.Get, func(got *fileContent) {
		switch {
		case got == nil || errors.Is(got.problem, errFileGone):
		case v.kind == filePDF, v.kind == fileOutside:
			v.launchButton("Open in default app")
		case got.problem != nil:
		case v.kind == filePicture:
			swapButton(v.actual, "Actual size", "Fit to window").
				Disabled(func() bool { return v.sameSize.Get() && !v.actual.Get() }).Style(s.Disabled(s.Opacity(alphaMuted)))
		case v.kind == fileMarkdown && !got.sourceOnly():
			swapButton(v.source, "View source", "View rendered")
		case v.kind == fileHTML:
			v.launchButton("Open in browser")
		}
	})
}

// launchButton builds the button that gives the file to another app.
func (v *fileView) launchButton(words string) {
	if v.a.opener.open != nil {
		textButton("file-launch", words, iconLaunch, nil).Label(words).OnClick(func() { v.a.handOver(v.target.handed) })
	}
}

// facts says how much there is of a file that is no text.
func (v *fileView) facts() string {
	switch got := v.read.Get(); {
	case got == nil || got.problem != nil:
		return ""
	case v.kind == filePDF:
		if papers := v.papers.Get(); papers != nil && len(got.pages) > 1 {
			return "Page " + grouped(papers.current()) + " of " + grouped(len(got.pages))
		}
		return plural(len(got.pages), "page")
	case v.kind == fileOutside:
		return "First page"
	case got.picture != nil:
		width, height := ui.ImageSize(got.picture)
		return grouped(int(width)) + " × " + grouped(int(height))
	}
	return ""
}

// swapButton builds the button between two ways to look at a file. It says where a
// press leads: there, and back while on.
func swapButton(on *ui.Signal[bool], there, back string) ui.Element {
	words := func() string {
		if on.Get() {
			return back
		}
		return there
	}
	return textButtonOf("file-swap", words, nil, nil).Label(words).Style(s.NoShrink(true)).OnClick(func() { on.Set(!on.Peek()) })
}

func (v *fileView) page() {
	ui.DynamicOn(v.read.Get, func(got *fileContent) {
		switch {
		case got == nil:
			v.waiting()
		case got.problem != nil:
			v.failed(got.problem)
		case got.pages != nil:
			v.paper(got.pages)
		case got.picture != nil:
			v.picture(got.picture)
		case v.kind == fileMarkdown && !got.sourceOnly():
			ui.Show(v.source.Get, func() { v.sourcePage(got) }, func() { v.renderedPage(got) })
		default:
			v.sourcePage(got)
		}
	})
}

// waiting says that the file is being read, once that takes a while.
func (v *fileView) waiting() {
	shown := ui.NewAnimated(0, ui.Animation{Duration: fadeTime, Delay: nameWait, NonMotion: true})
	shown.Set(1)
	inspectionPage(columnWidth, func() { label("Opening…").Style(ui.LiveOpacity(shown)) })
}

// failed says why the file does not show, and offers Finder for one that is there.
func (v *fileView) failed(why error) {
	path, reveal := v.target.Path, v.a.opener.reveal
	reason := ""
	if own, ok := errors.AsType[fileProblem](why); ok {
		reason = string(own)
	}
	inspectionPage(columnWidth, func() {
		ui.Text(withReason("Could not open "+v.name, reason)).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight))
		if path == "" {
			return
		}
		ui.Text(path).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCaption), s.LineHeight(lineHeight), s.TextColor(colors.muted))
		if reveal != nil && !errors.Is(why, errFileGone) && !errors.Is(why, errFileUnplaced) {
			textButton("file-reveal", revealLabel, iconFolder, nil).Label(revealLabel).Style(s.AlignSelf(s.Start), s.Margin(0, 0, 0, -padControl)).OnClick(func() { reveal(path) })
		}
	})
}

// sourceOnly reports whether a page of Markdown is too long to lay out.
//
// [LIVENESS] a page is laid out on the UI thread, for a second or more when it is long.
func (r *fileContent) sourceOnly() bool { return len(r.text) > previewRendered }

// renderedPage builds a page of Markdown as a reply is built.
func (v *fileView) renderedPage(got *fileContent) {
	a, found := v.a, v.find.marks()
	pagePane(ui.ScrollView(), v.place).Children(func() {
		ui.Column().Style(inspectionColumn).Children(func() {
			theme := markdownTheme()
			body := ui.Column().Style(s.Width(s.Fill))
			widest := fitTables(body, func() string { return got.text }, theme)
			body.Children(func() {
				ui.DynamicOn(func() replyLook {
					size := a.prefs.bodySize()
					return replyLook{size: size, wrap: a.prefs.Get().WrapCode, widest: widest(size)}
				}, func(look replyLook) {
					sized := *theme
					sized.FontSize, sized.TableMaxColumn = look.size, look.widest
					// [SECURITY] nothing is fetched for a page: with no LoadImage its pictures show as their descriptions, and a press on a link opens an address of the web or of mail alone.
					opts := markdown.Options{Theme: &sized, WrapCode: look.wrap}
					opts.EnableFrontmatter()
					markdown.View(got.text, &opts).HighlightText(found)
				})
			})
		})
	})
	v.find.bar(findInFile, found.Count)
}

// sourcePage builds the lines of a text, which starts at the line it was asked for
// with that line marked. The page of the files builds them with its comments.
func (v *fileView) sourcePage(got *fileContent) {
	if v.lines == nil {
		v.lines = &codeList{place: ui.NewScrollState(), find: &v.find.finder}
	}
	list := v.lines
	list.rows, list.at, list.wraps = func() []deskRow { return sourceRows(v.target.Path, got.lines, v.markedLines()) }, v.target.line, list.wraps || ui.Untrack(v.a.prefs.Get).WrapCode
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		if words := v.sourceNote(got); words != "" {
			label(words).Style(s.NoShrink(true), s.Padding(0, inspectionPad-edgeGap, gapLoose, inspectionPad-edgeGap))
		}
		list.build()
	})
}

// markedLines are the lines that the conversation changed, when that is known.
func (v *fileView) markedLines() map[int]bool {
	if v.marked == nil {
		return nil
	}
	return v.marked()
}

// sourceNote says what does not show of a text: its end, its rendered page, or the
// line it was asked for.
func (v *fileView) sourceNote(got *fileContent) string {
	var notes []string
	if got.size > 0 {
		notes = append(notes, "Showing the start of "+lengthText(got.size))
	}
	if v.kind == fileMarkdown && got.sourceOnly() {
		notes = append(notes, "Too long to show rendered")
	}
	if v.target.line > len(got.lines) {
		notes = append(notes, "Line "+strconv.Itoa(v.target.line)+" is past the last line here")
	}
	return strings.Join(notes, "  ·  ")
}

// spans are the runs of a line in the colors of its language.
func (l sourceLine) spans(lang *syntax.Language, inks *markdown.CodeColors) []ui.Span {
	if lang == nil {
		return []ui.Span{{Text: l.text}}
	}
	tokens, _ := lang.Tokenizer.Tokenize(l.text, l.state, nil)
	return tokenSpans(l.text, tokens, inks)
}

// longPicture is the minimum height-to-width ratio for reading a tall screenshot
// from the top. Fitting the entire page can make its text unreadable.
const longPicture = 3

// density is how many pixels of the screen a point takes.
func (v *fileView) density() float32 { return v.c.Scale().Get() * v.c.Zoom() }

// picture fits up to one layout point per image pixel, as in the conversation.
// Actual size uses one display pixel per image pixel, even on a Retina screen.
func (v *fileView) picture(of *ui.Bitmap) {
	width, height := ui.ImageSize(of)
	wide := func() float32 { return width / v.density() }
	tall := func() float32 { return height / v.density() }
	middle := s.Of(s.Align(s.Center), s.Justify(s.Center), s.Padding(inspectionPad))
	room := ui.Column().Style(s.Grow(1), s.MinHeight(0))
	size := room.Size()
	across := func() float32 { return size.Get().Width - 2*inspectionPad }
	down := func() float32 { return size.Get().Height - 2*inspectionPad }
	measured := func() bool { return across() > 0 && down() > 0 }
	// [CONTRACT] only the first size of the room chooses how a picture opens: from then on the person does.
	ui.Watch(measured, func(ready, _ bool) {
		if ready {
			v.actual.Set(height >= longPicture*width && across() >= wide() && down() < tall())
		}
	})
	whole := func() {
		ui.Watch(func() bool {
			return min(float32(1), across()/width, down()/height)*v.density() == 1
		}, func(same, _ bool) { v.sameSize.Set(same) })
		ui.Column().Style(middle, s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Image(of).Fit(ui.Contain).Label(v.name).Style(s.Width(s.Fill), s.Height(s.Fill), s.MaxWidth(width), s.MaxHeight(height))
		})
	}
	scrolled := func() {
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.ScrollBoth)).Children(func() {
			ui.Box().Style(middle, s.MinWidth(s.Fill), s.MinHeight(s.Fill)).Children(func() {
				ui.Image(of).Label(v.name).Style(s.Width(wide), s.Height(tall), s.NoShrink(true))
			})
		})
	}
	room.Children(func() {
		// Choose the opening scale before painting the first image frame.
		ui.Show(measured, func() { ui.Show(v.actual.Get, scrolled, whole) })
	})
}
