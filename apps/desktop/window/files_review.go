package window

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	// reviewPickerWidth is the width of the files beside the diff, and
	// reviewPickerRows how many changed files show above it, each in reviewRow.
	reviewPickerWidth = 236
	reviewPickerRows  = 3
	reviewRow         = listRow + gapLoose
	reviewTimeout     = 5 * time.Second
)

var iconCompare = icon(`<circle cx="4" cy="3.5" r="1.7"/><circle cx="4" cy="12.5" r="1.7"/><circle cx="12" cy="3.5" r="1.7"/><path d="M4 5.2v5.6M12 5.2V7c0 3-2 5.5-6.3 5.5"/>`)

// reviewStart is the file the review opens with: the first with a recorded edit,
// or else the first.
func reviewStart(state *timeline.State, files []timeline.FileChange) string {
	for _, f := range files {
		if f.Added+f.Removed > 0 && slices.ContainsFunc(state.FileEdits(f.Path), func(e timeline.FileEdit) bool { return e.Kind != timeline.FileEditUnknown }) {
			return f.Path
		}
	}
	if len(files) > 0 {
		return files[0].Path
	}
	return ""
}

// fileReview builds the files beside the diff of the selected one, which is
// target, or without it the first with a recorded edit. In a narrow window the
// files stand above the diff.
func (v *filesView) fileReview(cv *conversation, target string) {
	selected := ui.NewSignal(cmp.Or(target, reviewStart(cv.live.Peek(), v.changes.Peek().files)))
	box := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(gapLoose))
	size := box.Size()
	wide := func() bool { return size.Get().Width >= contextColumns }
	box.Style(s.When(wide, s.Direction(s.Horizontal), s.Gap(listApart), s.Align(s.Stretch)))
	box.Children(func() {
		picker := ui.Column().Style(s.NoShrink(true), s.MinHeight(0), s.Padding(0, listPad), s.When(wide, s.Width(reviewPickerWidth)))
		picker.Style(s.When(func() bool { return !wide() }, s.MaxHeight(reviewPickerRows*reviewRow+controlHeight+gapTight)))
		picker.Children(func() {
			v.filesPage(func(f timeline.FileChange) {
				ui.Row().Style(s.Height(reviewRow), s.Grow(1)).Children(func() { v.fileCell(f, selected) })
			}, func(it usedItem) { v.a.cards.usedLine(cardFiles, it, nil) })
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Gap(gapTight)).Children(func() {
			ui.DynamicOn(selected.Get, func(path string) { v.reviewFile(cv, path) })
		})
	})
}

// reviewFile builds the diff of one file: the edits of the conversation, or on
// demand the file on disk against HEAD.
func (v *filesView) reviewFile(cv *conversation, path string) {
	a := v.a
	root := ui.Untrack(func() string {
		r := a.workspaceOf(cv)
		if w, ok := a.spaces.places().byDir(r); ok {
			r, _ = a.spaces.folderIn(w, filepath.Dir(path))
		}
		return r
	})
	local := ui.NewSignal(false)
	ui.Row().Style(s.NoShrink(true), s.Gap(gapTight)).Children(func() {
		ui.Text(filepath.Base(path)).Tooltip(path).Style(stressed, s.FontSize(sizeUI), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
		ui.Spacer()
		if reviewPath(root, path) != "" {
			ui.Show(local.Get, func() {
				textButton("session-edits", "Session edits", iconChevronBack, nil).Label("Session edits").OnClick(func() { local.Set(false) })
			}, func() {
				textButton("compare-head", "Compare with HEAD", iconCompare, nil).Label("Compare with HEAD").
					Tooltip("Compare the local working tree with HEAD, including changes outside this session").OnClick(func() { local.Set(true) })
			})
		}
	})
	ui.Show(local.Get, func() { v.workingDiff(root, path) }, func() {
		cache := map[timeline.FileEdit][]diffRow{}
		at := ui.NewMemo(func() messagesHead { return messagesAt(cv.state()) })
		edits := ui.NewMemoFunc(func() []timeline.FileEdit { return at.Get().state.FileEdits(path) }, slices.Equal[[]timeline.FileEdit])
		ui.Dynamic(func() { reviewLines(sessionDiffCached(edits.Get(), cache)) })
	})
}

// workingDiff builds the diff of a file on disk against HEAD. Only this one reads
// from disk, as the person asks for it, and leaving it drops its result.
func (v *filesView) workingDiff(root, path string) {
	a := v.a
	label("Working tree vs HEAD").Tooltip("Includes changes outside this session")
	ctx, cancel := context.WithTimeout(a.daemon.ctx, reviewTimeout)
	ui.OnCleanup(cancel)
	result := ui.NewSignalFunc[[]diffRow](nil, nil)
	go func() {
		before, after, err := gitVersions(ctx, root, path)
		rows := diffRows(before, after)
		if err != nil {
			rows = noDiff(err)
		}
		a.daemon.post(func() {
			// [LIVENESS] a person who left the diff no longer waits for it; one that took too long says so.
			if ctx.Err() != context.Canceled {
				result.Set(rows)
			}
		})
	}()
	ui.Dynamic(func() {
		rows := result.Get()
		if rows == nil {
			label("Comparing…")
			return
		}
		reviewLines(rows)
	})
}
