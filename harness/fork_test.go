package harness

import (
	"net/http"
	"os"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// fork forks a Session from before the last message with a text, or as it
// stands for no text, and returns the new one.
func (r *rig) fork(id, text string) contract.SessionInfo {
	r.t.Helper()
	var request contract.Fork
	if text != "" {
		request.Before = r.messageID(id, text)
	}
	var out contract.SessionInfo
	if status := r.do(http.MethodPost, path(contract.RouteFork, id), request, &out); status != http.StatusCreated {
		r.t.Fatalf("fork before %q = %d, want 201", text, status)
	}
	return out
}

// A fork is a conversation of its own beside the one it was made from, which
// stays as it is and can be deleted. Its model is told, once, that what the
// tools changed after that point stays changed.
func TestAForkIsAConversationOfItsOwn(t *testing.T) {
	t.Parallel()
	call := models.ToolCall{ID: "c1", ToolID: "touch", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.ToolCalls(call), testkit.Text("two"))
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{testkit.NewFakeTool("touch", "touched")}
		cfg.ResolveWorkspace = func(asked string) (string, error) {
			stat, err := os.Stat(asked)
			if err != nil || !stat.IsDir() {
				return "", models.ErrorOf(models.CodeInvalidArgument, "workspace "+asked+" is not a directory")
			}
			return asked, nil
		}
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)

	fork := r.fork(s.ID, "second")
	if fork.ID == s.ID || fork.Title != "first (fork)" || fork.Workspace != s.Workspace || fork.Running {
		t.Errorf("the fork is %+v", fork)
	}
	if sessions := r.list().Sessions; len(sessions) != 2 {
		t.Errorf("the list holds %d Sessions, want both", len(sessions))
	}
	r.completes(s.ID, contract.Prompt{Text: "third"}, 3)
	holds(t, model, "first", offered, "second", "third")
	if status := r.do(http.MethodDelete, path(contract.RuntimeRouteSession, s.ID), nil, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	r.completes(fork.ID, contract.Prompt{Text: "another"}, 2)
	holds(t, model, "first", offered, "another", "notice session_rewound")
	r.completes(fork.ID, contract.Prompt{Text: "more"}, 3)
	holds(t, model, "first", offered, "another", "notice session_rewound", "more")

	again := r.fork(fork.ID, "another")
	if again.Title != "first (fork)" {
		t.Errorf("the fork of a fork is titled %q", again.Title)
	}
	r.completes(again.ID, contract.Prompt{Text: "a third"}, 2)
	holds(t, model, "first", offered, "a third", "notice session_rewound")
}

// The first Run of a fork is told of another model only when another one wrote
// the replies above, whatever wrote the message the fork was made at and the
// part the Session had left behind.
func TestAForkTellsTheModelWhoWroteTheRepliesAbove(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first", Model: haiku}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second", Model: sonnet}, 2)
	r.completes(s.ID, contract.Prompt{Text: "reworded", Model: sonnet, Before: r.messageID(s.ID, "second")}, 3)

	for text, runs := range map[string]int{"second": 2, "reworded": 3} {
		fork := r.fork(s.ID, text)
		if fork.Model != sonnet {
			t.Errorf("the fork before %q shows the model %s, want that message's", text, fork.Model)
		}
		r.completes(fork.ID, contract.Prompt{Text: "on haiku", Model: haiku}, runs)
		holds(t, model, "first", offered, "on haiku")
		r.completes(fork.ID, contract.Prompt{Text: "then sonnet", Model: sonnet}, runs+1)
		holds(t, model, "first", offered, "on haiku", "then sonnet", "notice model_changed")
		r.completes(r.fork(s.ID, text).ID, contract.Prompt{Text: "on sonnet", Model: sonnet}, runs)
		holds(t, model, "first", offered, "on sonnet", "notice model_changed")
	}
}

// A fork from before the first message starts an empty conversation, which is
// named after what is sent in it, unless the person had named the first.
func TestAForkBeforeTheFirstMessageIsNamedAfterItsOwn(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "by name"}, 1)
	fork := r.fork(s.ID, "by name")
	r.completes(fork.ID, contract.Prompt{Text: "by date"}, 1)
	holds(t, model, "by date", offered)
	if got := r.session(fork.ID).Title; got != "by date" {
		t.Errorf("the fork is titled %q", got)
	}
	r.rename(s.ID, "Sorting")
	fork = r.fork(s.ID, "by name")
	r.completes(fork.ID, contract.Prompt{Text: "by size"}, 1)
	if got := r.session(fork.ID).Title; got != "Sorting (fork)" {
		t.Errorf("the fork of a conversation the person named is titled %q", got)
	}
}

// A conversation is forked from before a message while its Run goes, and the
// Run goes on. Only a fork of the whole waits for its end.
func TestAForkWhileARunGoes(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("ok"))
	defer release()
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "first"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the model call", func() bool { return model.Calls() == 1 })
	if status := r.do(http.MethodPost, path(contract.RouteFork, s.ID), contract.Fork{}, nil); status != http.StatusConflict {
		t.Errorf("a fork of the whole while a Run goes = %d, want 409", status)
	}
	fork := r.fork(s.ID, "first")
	if fork.Running || fork.Messages != 0 {
		t.Errorf("the fork is %+v", fork)
	}
	release()
	testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	// The message, the notice of the tools and the reply.
	if whole := r.fork(s.ID, ""); whole.Messages != 3 {
		t.Errorf("the fork of the whole holds %d messages, want 3", whole.Messages)
	}
	if status := r.do(http.MethodPost, path(contract.RouteFork, s.ID), contract.Fork{Before: "no-such-message"}, nil); status != http.StatusBadRequest {
		t.Errorf("a fork before no message = %d, want 400", status)
	}
}

// A conversation can be forked mid-Run by entry number with a new workspace and
// a person-authored title; tools run after that entry still trigger the rewound
// notice and invalid options are refused.
func TestAForkAtMidRunWithWorkspaceAndTitle(t *testing.T) {
	t.Parallel()
	c1 := models.ToolCall{ID: "c1", ToolID: "touch", Arguments: []byte(`{}`)}
	c2 := models.ToolCall{ID: "c2", ToolID: "touch", Arguments: []byte(`{}`)}
	model := testkit.NewFakeModel(
		testkit.ToolCalls(c1), testkit.Text("done one"),
		testkit.ToolCalls(c2), testkit.Text("done two"),
		testkit.Text("branched"),
	)
	r := newRig(t, model, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{testkit.NewFakeTool("touch", "touched")}
		cfg.ResolveWorkspace = func(asked string) (string, error) {
			stat, err := os.Stat(asked)
			if err != nil || !stat.IsDir() {
				return "", models.ErrorOf(models.CodeInvalidArgument, "workspace "+asked+" is not a directory")
			}
			return asked, nil
		}
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)

	events, err := r.h.Runner().Events(t.Context(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var afterFirstTool uint64
	for _, e := range events {
		if e.Kind() == core.EventKindToolResultCommitted {
			afterFirstTool = e.Head().Number
			break
		}
	}
	if afterFirstTool == 0 {
		t.Fatal("missing tool_result_committed event")
	}

	otherDir := t.TempDir()
	var fork contract.SessionInfo
	req := contract.Fork{At: afterFirstTool, Workspace: otherDir, Title: "Baseline A"}
	if status := r.do(http.MethodPost, path(contract.RouteFork, s.ID), req, &fork); status != http.StatusCreated {
		t.Fatalf("fork at %d = %d, want 201", afterFirstTool, status)
	}
	if fork.Workspace != otherDir || fork.Title != "Baseline A" || fork.Running {
		t.Fatalf("fork = %+v", fork)
	}
	if fork.Last == nil || fork.Last.Status != string(core.RunStatusFailed) || fork.Last.Error != contract.CauseInterrupted {
		t.Fatalf("fork.Last = %+v, want interrupted run", fork.Last)
	}
	// Run 1 was settled as failed/interrupted, so this is the fork's 1st completed Run.
	r.completes(fork.ID, contract.Prompt{Text: "try A"}, 1)
	holds(t, model, "first", offered, "try A", "notice session_rewound")

	for name, bad := range map[string]contract.Fork{
		"both":      {Before: r.messageID(s.ID, "second"), At: afterFirstTool},
		"blank":     {Title: "   "},
		"missing":   {Workspace: otherDir + "/does-not-exist"},
		"past head": {At: events[len(events)-1].Head().Number + 10},
	} {
		if status := r.do(http.MethodPost, path(contract.RouteFork, s.ID), bad, nil); status != http.StatusBadRequest {
			t.Errorf("fork %s = %d, want 400", name, status)
		}
	}

	// A nested fork cut at an early entry inherited from A keeps B's workspace
	// when no new Workspace is supplied.
	var grandchild contract.SessionInfo
	if status := r.do(http.MethodPost, path(contract.RouteFork, fork.ID), contract.Fork{At: afterFirstTool}, &grandchild); status != http.StatusCreated {
		t.Fatalf("nested fork = %d, want 201", status)
	}
	if grandchild.Workspace != otherDir {
		t.Fatalf("nested fork workspace = %q, want parent B's %q", grandchild.Workspace, otherDir)
	}
}

// A helper that is a fork is one of its own: the marks of the time in which its
// parent was a helper itself are not its marks.
func TestAForkedHelperHasNoMarkOfItsParent(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	top := d.create(t.TempDir()).ID
	parent := d.spawn(top, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify, Output: contract.SpawnOutputNone})
	testkit.Eventually(t, "its report", func() bool { return d.metadata(parent)[contract.SessionNotified] == metadataTrue })
	testkit.Eventually(t, "both to rest", func() bool { return !d.h.isAdmitted(top) && !d.h.isAdmitted(parent) })
	d.detach(top, parent)
	d.completes(parent, contract.Prompt{Text: "a person"}, 2)
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify, Context: contract.SpawnContextFork})
	testkit.Eventually(t, "the report", func() bool { return slices.Contains(d.reported(parent), child) })
	if got := d.metadata(child)[contract.SessionSpawnOutput]; got != "" {
		t.Errorf("the output of the fork is %q, which its spawn did not ask for", got)
	}
}
