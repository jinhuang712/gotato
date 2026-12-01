package window

import (
	"context"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// conversation is one open Session: the state its Events fold into, and what
// the person did to its view. Its fields are read and written on the UI
// thread, except inbox, which the goroutine that reads the Daemon fills.
type conversation struct {
	id    string
	state *timeline.State
	stop  context.CancelFunc

	list ui.ListState
	md   markdown.Options
	// open holds the items the person unfolded, by their ID, and held those
	// whose fold the person turned and that still move.
	open, held map[string]bool
	// folded says the person folded the progress.
	folded bool
	// down says the connection to the Daemon dropped.
	down bool
	// problem is what the last message could not do, shown over the composer.
	problem string

	mu      sync.Mutex
	inbox   []gotato.Event
	waiting bool
}

// toggle opens or closes the fold of an item, as the person clicked it,
// and keeps the reader's place while it moves.
func (cv *conversation) toggle(key string) {
	cv.open[key] = !cv.open[key]
	if cv.held == nil {
		cv.held = map[string]bool{}
	}
	cv.held[key] = true
	cv.list.HoldPlace()
}

// conv returns the open conversation, or nil for a new one with no Session
// yet.
func (a *App) conv() *conversation {
	return a.convs[a.selected]
}

// open shows the conversation of a Session and starts following it.
func (a *App) open(id string) {
	a.selected, a.settingsShown = id, false
	a.pickedModel, a.pickedEffort = "", ""
	a.composer.Focus()
	if _, ok := a.convs[id]; ok || a.cfg.Backend == nil {
		return
	}
	ctx, stop := context.WithCancel(a.ctx)
	cv := &conversation{id: id, state: timeline.New(), stop: stop, open: map[string]bool{}}
	a.convs[id] = cv
	go a.follow(ctx, cv)
}

// follow reads the conversation's Events until ctx ends. It hands them to
// the UI thread in batches, so that a burst of deltas redraws once.
func (a *App) follow(ctx context.Context, cv *conversation) {
	err := a.cfg.Backend.Watch(ctx, cv.id, Watcher{
		Apply: func(e gotato.Event) { a.deliver(cv, e) },
		Reset: func() { a.cfg.Post(func() { cv.state = timeline.New() }) },
		Link:  func(up bool) { a.cfg.Post(func() { cv.down = !up }) },
	})
	if err != nil && ctx.Err() == nil {
		a.cfg.Post(func() { cv.down, cv.problem = true, err.Error() })
	}
}

// deliver queues one Event for the UI thread and asks for one drain of the
// queue, however many Events arrive before it runs.
func (a *App) deliver(cv *conversation, e gotato.Event) {
	cv.mu.Lock()
	cv.inbox = append(cv.inbox, e)
	ask := !cv.waiting
	cv.waiting = true
	cv.mu.Unlock()
	if ask {
		a.cfg.Post(func() { cv.drain() })
	}
}

// drain folds every queued Event into the state, on the UI thread.
func (cv *conversation) drain() {
	cv.mu.Lock()
	events := cv.inbox
	cv.inbox, cv.waiting = nil, false
	cv.mu.Unlock()
	for _, e := range events {
		cv.state.Apply(e)
	}
}

// send takes the composer's text as the next message.
func (a *App) send(kind string) {
	text := a.draft
	a.draft = ""
	a.composer.Focus()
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
	if cv != nil && cv.state.Run().Running {
		go a.queue(cv, contract.Message{Kind: kind, Text: text})
		return
	}
	go a.prompt(cv, prompt)
}

// prompt starts a Run, creating the conversation's Session first when it
// has none. It runs off the UI thread.
func (a *App) prompt(cv *conversation, p contract.Prompt) {
	id := ""
	if cv != nil {
		id = cv.id
	} else {
		info, err := a.cfg.Backend.NewSession(a.ctx, contract.NewSession{Workspace: a.workspace})
		if err != nil {
			a.cfg.Post(func() { a.draft, a.problem = p.Text, err.Error() })
			return
		}
		id = info.ID
		a.cfg.Post(func() {
			a.sessions = append([]contract.SessionInfo{info}, a.sessions...)
			a.open(id)
		})
	}
	err := a.cfg.Backend.Prompt(a.ctx, id, p)
	a.cfg.Post(func() { a.sent(id, p.Text, err) })
}

// queue queues a message for the Run in flight. It runs off the UI thread.
func (a *App) queue(cv *conversation, m contract.Message) {
	sent, err := a.cfg.Backend.Send(a.ctx, cv.id, m)
	a.cfg.Post(func() {
		if err == nil && sent.Queued {
			cv.state.NoteQueued(models.MessageID(sent.MessageID), m.Text)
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
	cv.problem = ""
	if err != nil {
		cv.problem = err.Error()
		if a.selected == id && a.draft == "" {
			a.draft = text
		}
	}
	cv.list.ScrollToEnd()
}

// abort stops the Run in flight of the open conversation.
func (a *App) abort() {
	cv := a.conv()
	if cv == nil || a.cfg.Backend == nil {
		return
	}
	go func() {
		if err := a.cfg.Backend.Abort(a.ctx, cv.id); err != nil {
			a.cfg.Post(func() { cv.problem = err.Error() })
		}
	}()
}
