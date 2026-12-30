package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// rollbackRig is a rig of one Session whose Admitter, Pin and ToolProvider log
// what a prompt takes and lets go of. It activates one Session at a time.
type rollbackRig struct {
	*rig

	id, dataDir string
	flags       *experimental.Store
	// unblock lets the model answer.
	unblock func()
	// during runs once, after a prompt was planned and before it is reserved.
	during func()
	// admitErr and pinFails refuse a prompt at their step.
	admitErr error
	pinFails func() error
	// modelsGone has no model offered any more.
	modelsGone atomic.Bool

	mu  sync.Mutex
	log []string
}

// goneModels offers no model once gone is true.
type goneModels struct {
	Models

	gone *atomic.Bool
}

func (m goneModels) Choose(id, effort string) (model, chosen string, err error) {
	if m.gone.Load() {
		return "", "", nil
	}
	return m.Models.Choose(id, effort)
}

// loggedAdmitter, loggedProvider and loggedPin are the ports of a rollbackRig.
type (
	loggedAdmitter struct{ r *rollbackRig }
	loggedProvider struct{ r *rollbackRig }
	loggedPin      struct {
		onePin

		release func()
	}
)

func (a loggedAdmitter) Admit(_ context.Context, admission host.Admission, _ host.Load) (func(), error) {
	if a.r.admitErr != nil {
		return nil, a.r.admitErr
	}
	return a.r.takes("admission", admission.SessionID), nil
}

func (p loggedProvider) Name() string { return "logged" }
func (p loggedProvider) Pin() (ToolPin, bool) {
	return loggedPin{release: p.r.takes("servers", p.r.id)}, false
}
func (p loggedProvider) Close() error { return nil }
func (p loggedPin) Release()          { p.release() }

// takes logs that the prompt of the Session took what, and returns the release
// that logs the end of it. A release asks the sessionBook, so it fails to return
// when it is called with the lock of that held.
func (r *rollbackRig) takes(what, session string) func() {
	note := func(line string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.log = append(r.log, line)
	}
	note("+" + what)
	return func() {
		line := "-" + what
		if !r.ownsScope(session) {
			line += " after the scope or the reservation"
		}
		note(line)
	}
}

// ownsScope reports whether a Run of the Session is admitted and has its scope.
func (r *rollbackRig) ownsScope(session string) bool {
	l := &r.h.sessions
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.entries[session] != nil && l.entries[session].inFlight != nil && l.entries[session].scope != nil
}

func (r *rollbackRig) logged() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.log)
}

func newRollbackRig(t *testing.T) *rollbackRig {
	t.Helper()
	model, unblock := blocked(testkit.Text("done"))
	r := &rollbackRig{dataDir: t.TempDir(), flags: experimental.New(""), unblock: unblock}
	on := true
	if _, err := r.flags.Set(contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	r.rig = newRig(t, model, func(c *testConfig) {
		c.DataDir, c.Bounds.MaxActiveSessions = r.dataDir, 1
		c.Models = goneModels{Models: accounts.New(accounts.Config{Getenv: rigEnv, CatalogDir: r.dataDir}), gone: &r.modelsGone}
		c.Proposals, c.Experimental = proposals.New("", t.TempDir()), r.flags
		c.Admitter, c.ToolProvider = loggedAdmitter{r}, loggedProvider{r}
		c.Registry = pinsWith(func(session models.SessionID, _ string) (func(), error) {
			if r.pinFails != nil {
				return nil, r.pinFails()
			}
			return r.takes("pin", string(session)), nil
		})
		c.Attachments = funcAttachmentStore{put: func(context.Context, string, []byte) (string, error) {
			if r.during != nil {
				once.Do(r.during)
			}
			return "blob", nil
		}}
	})
	t.Cleanup(unblock)
	r.id = r.create(t.TempDir()).ID
	return r
}

// starts starts a Run of p, which carries a file, and returns the refusal. A
// panic counts as one.
func (r *rollbackRig) starts(p contract.Prompt) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panicked: %v", v)
		}
	}()
	p.Attachments = []contract.Attachment{{Label: "File #1", Data: []byte("x")}}
	_, err = r.h.startRun(r.t.Context(), r.id, byPerson(p), nil)
	return err
}

// holdsNothing fails the test unless everything the prompts took is let go of,
// each once: a second end of a reservation panics.
func (r *rollbackRig) holdsNothing() {
	r.t.Helper()
	l := &r.h.sessions
	testkit.Eventually(r.t, "every Run to let go", func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, entry := range l.entries {
			if entry.inFlight != nil || entry.scope != nil {
				return false
			}
		}
		return true
	})
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := l.wait(ctx); err != nil {
		r.t.Errorf("a reservation still counts: %v", err)
	}
	if gate := r.h.admit; gate.runs != 0 || len(gate.sessions) != 0 {
		r.t.Errorf("the gate still counts %d Runs of %v", gate.runs, gate.sessions)
	}
	unlock, err := r.h.lockScopeForChange(r.id)
	if err != nil {
		r.t.Fatalf("the scope is still owned: %v", err)
	}
	unlock()
	if err := r.h.reserve(r.id); err != nil {
		r.t.Fatalf("the Session is still busy: %v", err)
	}
	r.h.unreserve(r.id)
}

// rollbackStage is a step at which a prompt is refused.
type rollbackStage struct {
	what   string
	prompt contract.Prompt
	// arm makes the step fail, and returns what mends it.
	arm func(t *testing.T, r *rollbackRig) (mend func())
	// refusal is part of the error, and log what was taken and let go of.
	refusal string
	log     []string
}

// all is the log of a prompt that took everything and let go of it in reverse.
var all = []string{"+admission", "+pin", "+servers", "-servers", "-pin", "-admission"}

var rollbackStages = []rollbackStage{
	{"the scope lock fails", contract.Prompt{Text: "hi"}, func(t *testing.T, r *rollbackRig) func() {
		t.Helper()
		locks := filepath.Join(r.dataDir, scopeLockDir)
		if err := errors.Join(os.RemoveAll(locks), os.WriteFile(locks, nil, scopeLockFileMode)); err != nil {
			t.Fatal(err)
		}
		return func() { _ = os.Remove(locks) }
	}, "create scope lock dir", nil},
	{"the Session is deleted meanwhile", contract.Prompt{Text: "hi"}, func(t *testing.T, r *rollbackRig) func() {
		t.Helper()
		r.during = func() {
			if err := r.h.runner.DeleteSession(t.Context(), r.id); err != nil {
				t.Error(err)
			}
		}
		return nil
	}, "no such Session", nil},
	{"its model is offered no more", contract.Prompt{Text: "hi"}, func(t *testing.T, r *rollbackRig) func() {
		t.Helper()
		r.unblock()
		r.during = func() {
			if _, err := r.h.startRun(t.Context(), r.id, byPerson(contract.Prompt{Text: "another prompt", Effort: "low"}), nil); err != nil {
				t.Error(err)
			}
			testkit.Eventually(t, "the other Run to end", func() bool { return !r.h.isAdmitted(r.id) })
			r.modelsGone.Store(true)
		}
		return nil
	}, "is not offered", all},
	{"remember is turned off meanwhile", contract.Prompt{Text: contract.RememberCommand}, func(t *testing.T, r *rollbackRig) func() {
		t.Helper()
		r.during = func() {
			off := false
			if _, err := r.flags.Set(contract.SetExperimental{Remember: &off}); err != nil {
				t.Error(err)
			}
		}
		return nil
	}, errRememberDisabled.Error(), nil},
	{"the Admitter refuses", contract.Prompt{Text: "hi"}, func(_ *testing.T, r *rollbackRig) func() {
		r.admitErr = errors.New("too many")
		return nil
	}, "too many", nil},
	{"Pin fails", contract.Prompt{Text: "hi"}, func(_ *testing.T, r *rollbackRig) func() {
		r.pinFails = func() error { return errors.New("no rules") }
		return nil
	}, "no rules", []string{"+admission", "-admission"}},
	{"Pin panics", contract.Prompt{Text: "hi"}, func(_ *testing.T, r *rollbackRig) func() {
		r.pinFails = func() error { panic("a bug in Pin") }
		return nil
	}, "panicked: a bug in Pin", []string{"+admission", "-admission"}},
	{"the notices fail", contract.Prompt{Text: "hi", Before: "nobody"}, func(*testing.T, *rollbackRig) func() { return nil }, "nobody", all},
	{"the Runner refuses", contract.Prompt{Text: "hi"}, func(t *testing.T, r *rollbackRig) func() {
		t.Helper()
		other := r.create(t.TempDir()).ID
		if _, err := r.h.startRun(t.Context(), other, byPerson(contract.Prompt{Text: "work"}), nil); err != nil {
			t.Fatal(err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.log = nil
		return r.unblock
	}, host.ErrOverloaded.Error(), all},
}

// A prompt refused at any step lets go of all it took, the last first and the
// reservation at the very end, and of each once.
func TestARefusedPromptRollsBackWhatItTook(t *testing.T) {
	t.Parallel()
	for _, stage := range rollbackStages {
		t.Run(stage.what, func(t *testing.T) {
			t.Parallel()
			r := newRollbackRig(t)
			mend := stage.arm(t, r)
			if err := r.starts(stage.prompt); err == nil || !strings.Contains(err.Error(), stage.refusal) {
				t.Fatalf("the prompt = %v, want a refusal with %q", err, stage.refusal)
			}
			// launch answers before it lets go.
			testkit.Eventually(t, "the releases", func() bool { return len(r.logged()) >= len(stage.log) })
			if got := r.logged(); !slices.Equal(got, stage.log) {
				t.Errorf("took and let go of %q, want %q", got, stage.log)
			}
			if mend != nil {
				mend()
			}
			r.holdsNothing()
		})
	}
}

// A rollback after a handover lets go of nothing: that is for the new owner.
func TestPromptResourcesHandedOverAreNotRolledBack(t *testing.T) {
	t.Parallel()
	var got []int
	var held runResources
	for i := range 3 {
		held.add(func() { got = append(got, i) })
	}
	release := held.handOver()
	if held.rollback() || len(got) != 0 {
		t.Fatalf("the rollback after the handover released %v", got)
	}
	release()
	if !slices.Equal(got, []int{2, 1, 0}) {
		t.Errorf("released in the order %v, want the last first", got)
	}
	got = nil
	kept := runResources{releases: held.releases}
	if !kept.rollback() || !slices.Equal(got, []int{2, 1, 0}) {
		t.Errorf("the rollback released %v, want all, the last first", got)
	}
}
