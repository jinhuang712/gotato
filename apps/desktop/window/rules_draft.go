package window

import (
	"context"
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// rulesPause is how long after the last key the rules are saved.
const rulesPause = 800 * time.Millisecond

// rulesDraft is the text of the rules of one Workspace as the person edits it.
// text is what the field holds, and saved the text the file is known to hold:
// the next save starts from it.
type rulesDraft struct {
	daemon *daemon
	// changed takes the Workspace as a save left it, and listed the list of
	// them that was read to end a conflict.
	changed func(w contract.WorkspaceInfo)
	listed  func(list contract.WorkspaceList)

	id    string
	text  *ui.Signal[string]
	saved string
	// saving says a save of the text sent is on its way, and stop cancels the
	// pause that ends in a save, when one runs.
	saving bool
	sent   string
	stop   func()
	// clock runs the pause.
	clock *ui.Context
	// conflict says the file was changed meanwhile and the person has not
	// said which text wins, and failed is why the last save did not go.
	conflict *ui.Signal[bool]
	failed   *ui.Signal[string]
}

// draftOf returns the draft of a Workspace's rules, made the first time from
// what the window left unsaved as it closed, or else from the file's text.
func (s *spaceState) draftOf(w contract.WorkspaceInfo) *rulesDraft {
	d := s.rules[w.ID]
	if d == nil {
		d = &rulesDraft{
			daemon: s.a.daemon, changed: s.replace,
			listed: func(list contract.WorkspaceList) {
				s.list.hear(list)
				s.followList()
			},
			id: w.ID, text: ui.NewSignal(w.Rules), saved: w.Rules, conflict: ui.NewSignal(false), failed: ui.NewSignal(""),
		}
		if left, ok := s.a.prefs.Peek().RulesLeft[w.ID]; ok {
			d.text, d.saved = ui.NewSignal(left.Text), left.From
			d.read(w.Rules)
		}
		s.rules[w.ID] = d
	}
	return d
}

// dirty says the field holds what the file does not.
func (d *rulesDraft) dirty() bool { return d.text.Peek() != d.saved }

// read takes the file's text as the Daemon listed it: the field follows it
// unless the person typed what is not saved, or a save is on its way.
func (d *rulesDraft) read(file string) {
	switch {
	case d.saving:
	case !d.dirty():
		d.text.Set(file)
		d.saved = file
	case d.text.Peek() == file:
		d.saved = file
	}
}

// typed arms the pause that ends in a save: the rules are saved once the
// person stopped typing for rulesPause.
func (d *rulesDraft) typed() {
	d.cancelPause()
	if d.conflict.Peek() {
		return
	}
	d.stop = d.clock.After(rulesPause, func() {
		d.stop = nil
		d.save()
	})
}

// cancelPause drops the pause that was to end in a save.
func (d *rulesDraft) cancelPause() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
}

// save sends the rules to the Daemon, from the text the last save left
// in the file. One save goes at a time, and none while a conflict waits for
// the person's answer.
func (d *rulesDraft) save() {
	d.cancelPause()
	text := d.text.Peek()
	if d.saving || d.conflict.Peek() || text == d.saved {
		return
	}
	d.saving, d.sent = true, text
	change := contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: d.saved, Text: text}}
	ask(d.daemon, func(daemon Backend, ctx context.Context) (contract.WorkspaceInfo, error) {
		return daemon.ChangeWorkspace(ctx, d.id, change)
	}, func(w contract.WorkspaceInfo, err error) { d.answered(text, w, err) })
}

// closeWait is the longest that closing the window waits for the Daemon to
// save the rules.
const closeWait = 2 * time.Second

// keepRules saves the rules of every Workspace that the pause or a save under
// way has not saved yet, and waits for it, as the window closes. What the Daemon
// does not take, as in a conflict, is kept for the next time the window opens.
func (s *spaceState) keepRules() {
	backend, ok := s.a.daemon.reach()
	if !ok {
		return
	}
	// [LIVENESS] a Daemon that does not answer cannot keep the window from closing.
	ctx, cancel := context.WithTimeout(s.a.daemon.ctx, closeWait)
	defer cancel()
	before := s.a.prefs.Peek().RulesLeft
	left := maps.Clone(before)
	maps.DeleteFunc(left, func(id string, _ contract.ChangeRules) bool {
		_, ok := s.byID(id)
		return !ok && s.list.heard()
	})
	for id, d := range s.rules {
		d.keep(ctx, backend)
		delete(left, id)
		if d.dirty() {
			// [DATA-LOSS] nobody asks the person which text wins once the window is gone.
			put(&left, id, contract.ChangeRules{From: d.saved, Text: d.text.Peek()})
		}
	}
	if maps.Equal(left, before) {
		return
	}
	s.a.prefs.change(func(p *Prefs) {
		// What this window found unsaved is settled or still in left.
		maps.DeleteFunc(p.RulesLeft, func(id string, _ contract.ChangeRules) bool {
			_, found := before[id]
			return found
		})
		for id, change := range left {
			put(&p.RulesLeft, id, change)
		}
	})
}

// keep saves at once what the pause or a save under way has not saved yet.
func (d *rulesDraft) keep(ctx context.Context, backend Backend) {
	d.cancelPause()
	if !d.dirty() || d.conflict.Peek() {
		return
	}
	change := &contract.ChangeRules{From: d.saved, Text: d.text.Peek()}
	_, err := backend.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
	if d.saving && client.IsCode(err, string(models.CodeConflict)) {
		// The save under way reached the file first.
		change.From = d.sent
		_, err = backend.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
	}
	if err == nil {
		d.saved = change.Text
	}
}

// answered takes the Daemon's answer to a save of text. A save of rules
// that typing went on past follows at once when no pause waits to send them.
func (d *rulesDraft) answered(text string, w contract.WorkspaceInfo, err error) {
	d.saving = false
	switch {
	case err == nil:
		d.saved = text
		d.failed.Set("")
		d.changed(w)
		if d.dirty() && d.stop == nil {
			d.save()
		}
	case client.IsCode(err, string(models.CodeConflict)):
		// The save started from a text the file no longer holds.
		d.conflict.Set(true)
	default:
		d.failed.Set(sentence("The rules were not saved: " + reasonOf(err)))
	}
}

// rulesAnswer is the person's answer to a conflict of the rules.
type rulesAnswer int

const (
	// useFile drops the person's text for the file's.
	useFile rulesAnswer = iota
	// keepMine writes the person's text over the file's.
	keepMine
)

// resolve ends a conflict of the rules. The file's text is read again
// first, since the Agent may have changed it once more.
func (d *rulesDraft) resolve(answer rulesAnswer) {
	ask(d.daemon, Backend.Workspaces, func(list contract.WorkspaceList, err error) {
		if err != nil {
			d.failed.Set(sentence("The rules could not be read: " + reasonOf(err)))
			return
		}
		d.settle(list, answer)
	})
}

// settle applies the person's answer to a conflict, given the list
// the Daemon gave after it.
func (d *rulesDraft) settle(list contract.WorkspaceList, answer rulesAnswer) {
	d.listed(list)
	file := ""
	for _, w := range list.Workspaces {
		if w.ID == d.id {
			file = w.Rules
		}
	}
	d.conflict.Set(false)
	d.failed.Set("")
	d.saved = file
	if answer == useFile {
		d.text.Set(file)
		return
	}
	d.save()
}
