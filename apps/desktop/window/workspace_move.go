package window

import (
	"cmp"
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// workIn makes a conversation work in dir, or in no folder when dir is "". With
// cv nil it is the place of the next conversation.
func (s *spaceState) workIn(cv *conversation, dir string) {
	switch {
	case cv != nil:
		s.move(cv, dir)
	case dir != s.a.workspace.Peek():
		s.a.workspace.Set(dir)
		s.a.catalog.ask()
	}
}

// workLater is workIn for a folder that is known later, as the person chooses
// or makes it: it is the place of the conversation that is open now, which its
// first message may make meanwhile. A new conversation the person began since has
// a place of its own.
func (s *spaceState) workLater() func(dir string) {
	cv, started := s.a.convs.currentPeek(), s.a.started.Peek()
	return func(dir string) {
		switch {
		case cv != nil:
			s.workIn(cv, dir)
		case s.a.started.Peek() == started:
			s.workIn(s.a.convs.currentPeek(), dir)
		}
	}
}

// move makes a conversation work in dir from its next message on.
func (s *spaceState) move(cv *conversation, dir string) {
	if dir == ui.Untrack(func() string { return s.a.workspaceOf(cv) }) {
		return
	}
	cv.problem.Set("")
	// [CONCURRENCY] a message sent right after a pick waits for the Daemon's answer, so its Run goes in the folder picked.
	turn := cv.takeTurn()
	s.a.convs.sessions.change(changed(cv.id, func(info *contract.SessionInfo) { info.Workspace = dir }, func(daemon Backend, ctx context.Context) error {
		defer turn()()
		_, err := daemon.SetSessionWorkspace(ctx, cv.id, contract.SetSessionWorkspace{Workspace: dir, Detach: dir == ""})
		return err
	}), func(err error) {
		if err != nil {
			cv.problem.Set(notMoved(err))
		}
	})
}

// notMoved says why a conversation still works where it did.
func notMoved(err error) string {
	if client.IsCode(err, string(models.CodeBusy)) {
		return "The folder did not change, since a task runs. Pick it again once the task ends."
	}
	return problemOf("The folder did not change", err)
}

// pickFolder lets the person choose the folder the conversation works in
// with the system's dialog. With no folder selected, the dialog opens at Home.
func (s *spaceState) pickFolder() {
	from := ui.Untrack(func() string { return s.a.workspaceOf(s.a.convs.currentPeek()) })
	s.askFolder(cmp.Or(from, s.a.cfg.Home), s.workLater())
}

// movedLine builds the quiet line over a message of the person that says where
// the conversation works from there on, when that is another place than before.
func (a *App) movedLine(cv *conversation, it *timeline.Item) {
	type movedNote struct {
		words string
		icon  *ui.SVG
	}
	ui.DynamicOn(func() movedNote {
		cv.state()
		words := a.movedWords(it.Moved)
		if words == "" {
			return movedNote{}
		}
		return movedNote{words: words, icon: a.spaces.places().icon(it.Moved.Folder)}
	}, func(n movedNote) {
		if n.words != "" {
			noteOver("moved", n.icon, n.words)
		}
	})
}

// noteOver builds a quiet line over a message.
func noteOver(key string, svg *ui.SVG, words string) {
	ui.Row().Key(key).Style(style.Justify(style.End), style.Gap(gapTight-1), style.Padding(0, gapTight/2, gapLoose, 0), style.TextColor(colors.text2)).Children(func() {
		ui.Icon(svg).Style(style.Width(toolIconSize), style.Height(toolIconSize), style.NoShrink(true))
		ui.Text(words).Style(style.FontSize(sizeCaption), style.SingleLine(true), style.MinWidth(0))
	})
}

// movedWords says where a conversation works now, and nothing for no change.
func (a *App) movedWords(to *timeline.Place) string {
	switch {
	case to == nil:
		return ""
	case to.Name != "":
		return "Now working in " + to.Name
	case to.Folder == "":
		return "Now working without a folder"
	}
	return "Now working in " + a.spaces.places().folder(to.Folder)
}
