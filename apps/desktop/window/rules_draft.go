package window

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// codeConflict is the code of the Daemon's refusal of a change of the rules
// that started from a text the file no longer holds.
const codeConflict = "conflict"

// rulesDraft is the text of the rules of one Workspace as the person edits it.
// text is what the field holds, and saved the text the file is known to hold:
// the next save starts from it.
type rulesDraft struct {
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

// draftOf returns the draft of a Workspace's rules, made from the file's
// text the first time.
func (s *spaceState) draftOf(w contract.WorkspaceInfo) *rulesDraft {
	d := s.rules[w.ID]
	if d == nil {
		d = &rulesDraft{id: w.ID, text: ui.NewSignal(w.Rules), saved: w.Rules, conflict: ui.NewSignal(false), failed: ui.NewSignal("")}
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

// rulesTyped arms the pause that ends in a save: the rules are saved once the
// person stopped typing for rulesPause.
func (s *spaceState) rulesTyped(d *rulesDraft) {
	d.cancelPause()
	if d.conflict.Peek() || d.clock == nil {
		return
	}
	d.stop = d.clock.After(rulesPause, func() {
		d.stop = nil
		s.saveRules(d)
	})
}

// cancelPause drops the pause that was to end in a save.
func (d *rulesDraft) cancelPause() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
}

// saveRules sends the rules to the Daemon, from the text the last save left
// in the file. One save goes at a time, and none while a conflict waits for
// the person's answer.
func (s *spaceState) saveRules(d *rulesDraft) {
	d.cancelPause()
	text := d.text.Peek()
	if d.saving || d.conflict.Peek() || text == d.saved || s.a.daemon.Backend == nil {
		return
	}
	d.saving, d.sent = true, text
	change := contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: d.saved, Text: text}}
	ask(s.a.daemon, func(ctx context.Context) (contract.WorkspaceInfo, error) {
		return s.a.daemon.ChangeWorkspace(ctx, d.id, change)
	}, func(w contract.WorkspaceInfo, err error) { s.rulesSaved(d, text, w, err) })
}

// closeWait is the longest that closing the window waits for the Daemon to
// save the rules.
const closeWait = 2 * time.Second

// keepRules saves the rules of every Workspace that the pause or a save under
// way has not saved yet, and waits for it, as the window closes.
func (s *spaceState) keepRules() {
	if s.a.daemon.Backend == nil {
		return
	}
	// [LIVENESS] a Daemon that does not answer cannot keep the window from closing.
	ctx, cancel := context.WithTimeout(s.a.daemon.ctx, closeWait)
	defer cancel()
	for _, d := range s.rules {
		d.cancelPause()
		if !d.dirty() || d.conflict.Peek() {
			continue
		}
		change := &contract.ChangeRules{From: d.saved, Text: d.text.Peek()}
		_, err := s.a.daemon.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
		if d.saving && client.IsCode(err, codeConflict) {
			// The save under way reached the file first.
			change.From = d.sent
			_, err = s.a.daemon.ChangeWorkspace(ctx, d.id, contract.ChangeWorkspace{Rules: change})
		}
		if err == nil {
			d.saved = change.Text
		}
	}
}

// rulesSaved takes the Daemon's answer to a save of text. A save of rules
// that typing went on past follows at once when no pause waits to send them.
func (s *spaceState) rulesSaved(d *rulesDraft, text string, w contract.WorkspaceInfo, err error) {
	d.saving = false
	switch {
	case err == nil:
		d.saved = text
		d.failed.Set("")
		s.replace(w)
		if d.dirty() && d.stop == nil {
			s.saveRules(d)
		}
	case client.IsCode(err, codeConflict):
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

// answerConflict ends a conflict of the rules. The file's text is read again
// first, since the Agent may have changed it once more.
func (s *spaceState) answerConflict(d *rulesDraft, answer rulesAnswer) {
	if s.a.daemon.Backend == nil {
		return
	}
	ask(s.a.daemon, s.a.daemon.Workspaces, func(list contract.WorkspaceList, err error) {
		if err != nil {
			d.failed.Set(sentence("The rules could not be read: " + reasonOf(err)))
			return
		}
		s.settleConflict(d, list, answer)
	})
}

// settleConflict applies the person's answer to a conflict, given the list
// the Daemon gave after it.
func (s *spaceState) settleConflict(d *rulesDraft, list contract.WorkspaceList, answer rulesAnswer) {
	s.gen++
	s.set(list)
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
	s.saveRules(d)
}
