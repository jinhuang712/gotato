package window

import (
	"context"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// conversation is one open Session: the state its Events fold into, and what
// the person did to its view. Its fields are read and written on the UI
// thread, except inbox, which the goroutine that reads the Daemon fills.
type conversation struct {
	id   string
	stop context.CancelFunc
	// live holds the state the Events fold into. The state changes in place,
	// so what changes it tells the signal, and a view reads it with state.
	live *ui.Signal[*timeline.State]

	// list is the stream's list, once the view made it. place is where the
	// list was scrolled to, which the list of a later view starts at, and
	// atEnd says the list showed its end when it was last seen: such a
	// conversation opens at its end again, whatever came since.
	list  *ui.ListElement[streamRow, string]
	place *ui.ScrollState
	atEnd bool
	// theme is the look of the replies' Markdown, once the view made it.
	theme *markdown.Theme
	// open holds the items the person unfolded, by their ID, and held those
	// whose fold the person turned and that still move.
	open *ui.Set[string]
	held map[string]bool
	// folded says the person folded the progress.
	folded *ui.Signal[bool]
	// down says the connection to the Daemon dropped.
	down *ui.Signal[bool]
	// problem is what the last message could not do, shown over the composer.
	problem *ui.Signal[string]
	// stopAsked is the Run the person asked to stop, which is asked once.
	stopAsked models.RunID
	// lastQueued is closed once the Daemon answered the last message the
	// person queued. It is nil before the first.
	lastQueued chan struct{}

	mu      sync.Mutex
	inbox   []core.Event
	waiting bool
}

// newConversation returns the conversation of a Session with no Event yet.
func newConversation(id string, stop context.CancelFunc) *conversation {
	return &conversation{
		id: id, stop: stop, live: ui.NewSignal(timeline.New()), open: ui.NewSet[string](), place: ui.NewScrollState(), atEnd: true,
		held: map[string]bool{}, folded: ui.NewSignal(false), down: ui.NewSignal(false), problem: ui.NewSignal(""),
	}
}

// state is what the conversation's Events folded into so far. A binding
// that calls it runs again after every Event.
func (cv *conversation) state() *timeline.State { return cv.live.Get() }

// toggle opens or closes the fold of an item, as the person clicked it,
// and keeps the reader's place while it moves.
func (cv *conversation) toggle(key string) {
	cv.open.Toggle(key)
	cv.held[key] = true
	cv.holdPlace()
}

// holdPlace keeps the row under the pointer where it is while the rows
// around it change height.
func (cv *conversation) holdPlace() {
	if cv.list != nil {
		cv.list.HoldPlace()
	}
}

// scrollToEnd shows the end of the conversation.
func (cv *conversation) scrollToEnd() {
	if cv.list != nil {
		cv.list.ScrollToEnd()
	}
}

// conv returns the open conversation, or nil for a new one with no Session
// yet. A binding that calls it follows which one is open.
func (a *App) conv() *conversation {
	return a.convs[a.selected.Get()]
}

// convID is the ID of the open conversation, and "" while none is open. It
// is the key what shows one conversation is made anew by.
func (a *App) convID() string {
	if cv := a.conv(); cv != nil {
		return cv.id
	}
	return ""
}

// focusComposer puts the keyboard in the composer.
func (a *App) focusComposer() {
	if a.composer != nil {
		a.composer.Focus()
	}
}

// open shows the conversation of a Session and starts following it.
func (a *App) open(id string) {
	a.settingsShown.Set(false)
	a.pickedModel.Set("")
	a.pickedEffort.Set("")
	a.focusComposer()
	if _, ok := a.convs[id]; !ok && a.cfg.Backend != nil {
		ctx, stop := context.WithCancel(a.ctx)
		cv := newConversation(id, stop)
		a.convs[id] = cv
		go a.follow(ctx, cv)
	}
	a.selected.Set(id)
}

// follow reads the conversation's Events until ctx ends. It hands them to
// the UI thread in batches, so that a burst of deltas redraws once.
func (a *App) follow(ctx context.Context, cv *conversation) {
	err := a.cfg.Backend.Watch(ctx, cv.id, Watcher{
		Apply: func(e core.Event) { a.deliver(cv, e) },
		Reset: func() { a.cfg.Post(func() { cv.live.Set(timeline.New()) }) },
		Link:  func(up bool) { a.cfg.Post(func() { cv.down.Set(!up) }) },
	})
	if err != nil && ctx.Err() == nil {
		a.cfg.Post(func() {
			cv.down.Set(true)
			cv.problem.Set(err.Error())
		})
	}
}

// deliver queues one Event for the UI thread and asks for one drain of the
// queue, however many Events arrive before it runs.
func (a *App) deliver(cv *conversation, e core.Event) {
	cv.mu.Lock()
	cv.inbox = append(cv.inbox, e)
	ask := !cv.waiting
	cv.waiting = true
	cv.mu.Unlock()
	if ask {
		a.cfg.Post(func() { cv.drain() })
	}
}

// drain folds every queued Event into the state, on the UI thread, and
// tells what shows the state that it changed.
func (cv *conversation) drain() {
	cv.mu.Lock()
	events := cv.inbox
	cv.inbox, cv.waiting = nil, false
	cv.mu.Unlock()
	state := cv.live.Peek()
	for _, e := range events {
		state.Apply(e)
	}
	if len(events) > 0 {
		cv.live.Notify()
	}
}

// send takes the composer's text as the next message.
func (a *App) send(kind string) {
	text := a.draft.Peek()
	a.draft.Set("")
	a.focusComposer()
	a.submit(kind, text)
}

// submit sends one message: the first message of a new conversation creates
// its Session, a message during a Run is queued as kind, and any other
// starts a Run.
func (a *App) submit(kind, text string) {
	if a.cfg.Backend == nil || strings.TrimSpace(text) == "" {
		return
	}
	cv := a.conv()
	prompt := contract.Prompt{Text: text, Model: a.model(), Effort: a.effort()}
	if cv != nil && cv.state().Run().Running {
		a.queueNext(cv, contract.Message{Kind: kind, Text: text})
		return
	}
	go a.prompt(cv, a.workspace.Peek(), prompt)
}

// prompt starts a Run, creating the conversation's Session first when it
// has none, in workspace. It runs off the UI thread.
func (a *App) prompt(cv *conversation, workspace string, p contract.Prompt) {
	id := ""
	if cv != nil {
		id = cv.id
	} else {
		info, err := a.cfg.Backend.NewSession(a.ctx, contract.NewSession{Workspace: workspace})
		if err != nil {
			a.cfg.Post(func() {
				a.draft.Set(p.Text)
				a.problem.Set(err.Error())
			})
			return
		}
		id = info.ID
		a.cfg.Post(func() {
			a.sessions.Set(append([]contract.SessionInfo{info}, a.sessions.Peek()...))
			a.open(id)
		})
	}
	err := a.cfg.Backend.Prompt(a.ctx, id, p)
	a.cfg.Post(func() { a.sent(id, p.Text, err) })
}

// queueNext queues a message for the Run in flight, off the UI thread and
// after the ones queued before it, so that the Daemon takes them in the order
// the person sent them.
func (a *App) queueNext(cv *conversation, m contract.Message) {
	before, done := cv.lastQueued, make(chan struct{})
	cv.lastQueued = done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		a.queue(cv, m)
	}()
}

// queue queues a message for the Run in flight. It runs off the UI thread.
func (a *App) queue(cv *conversation, m contract.Message) {
	sent, err := a.cfg.Backend.Send(a.ctx, cv.id, m)
	a.cfg.Post(func() {
		if err == nil && sent.Queued {
			cv.live.Peek().NoteQueued(models.MessageID(sent.MessageID), m.Text)
			cv.live.Notify()
		}
		a.sent(cv.id, m.Text, err)
	})
}

// sent records how a message went: a refused one goes back into the
// composer with the reason over it.
func (a *App) sent(id, text string, err error) {
	cv := a.convs[id]
	if cv == nil {
		return
	}
	cv.problem.Set("")
	if err != nil {
		cv.problem.Set(err.Error())
		if a.selected.Peek() == id && a.draft.Peek() == "" {
			a.draft.Set(text)
		}
	}
	cv.scrollToEnd()
}

// abort stops the Run in flight of the open conversation. One stop of a Run
// is one request: a further press while that Run is stopping asks the Daemon
// for nothing, unless the Daemon refused the first.
func (a *App) abort() {
	cv := a.conv()
	if cv == nil || a.cfg.Backend == nil {
		return
	}
	run := cv.live.Peek().Run()
	if run.Running && run.ID != "" && cv.stopAsked == run.ID {
		return
	}
	cv.stopAsked = run.ID
	go func() {
		if err := a.cfg.Backend.Abort(a.ctx, cv.id); err != nil {
			a.cfg.Post(func() {
				cv.problem.Set(err.Error())
				// The stop did not reach the Run, so the next press asks again.
				cv.stopAsked = ""
			})
		}
	}()
}
