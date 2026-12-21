package host_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// listed is the listing view of the rig's Session, from the store alone.
func (r *rewindRig) listed() record.Info {
	r.t.Helper()
	loaded, err := r.st.Records.Load(context.Background(), r.id)
	if err != nil {
		r.t.Fatal(err)
	}
	return loaded.Header.Info
}

// lastSaid fails the test unless the list says that the last Run completed
// and answered want.
func (r *rewindRig) lastSaid(when, want string) {
	r.t.Helper()
	info := r.listed()
	if info.LastRun == nil || info.LastRun.Status != core.RunStatusCompleted || info.LastRun.EndedAt.IsZero() || info.LastReply != want {
		r.t.Errorf("%s the list says %+v and %q, want a completed Run that answered %q", when, info.LastRun, info.LastReply, want)
	}
}

// answering is a rig whose Agent answers each prompt with "re: " and its text.
// It keeps no Session in memory, so every call reads the Session anew.
func answering(t *testing.T) *rewindRig {
	t.Helper()
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("re: " + models.TextOf(request.Messages[len(request.Messages)-1])), nil
	})
	rig := &rewindRig{t: t, model: model}
	rig.runner, rig.st = newRunnerWith(t, noWarm, profile.AgentProfile{Name: "echo", Model: model})
	return rig
}

// The list says how the last Run ended and what it answered, from the write
// that ended the Run. A compaction, a write of metadata and a Rewind keep it
// true, also when the Session is read anew from its last Checkpoint.
func TestTheListSaysHowTheLastRunEnded(t *testing.T) {
	t.Parallel()
	rig := answering(t)
	ctx := context.Background()
	rig.say("one")
	rig.lastSaid("after a Run", "re: one")
	rig.say("two")
	rig.lastSaid("after the next", "re: two")
	rig.compact()
	rig.lastSaid("after a compaction", "re: two")
	if err := rig.runner.SetMetadata(ctx, rig.id, map[string]string{"title": "Plans"}); err != nil {
		t.Fatal(err)
	}
	rig.lastSaid("after a write from the Checkpoint on", "re: two")
	rig.back("two")
	rig.lastSaid("gone back to before the second", "re: one")
}

// A Run that ended in the Session a clone was copied from is none of the
// clone's, also once the clone is read anew.
func TestACloneListsNoRunOfItsParent(t *testing.T) {
	t.Parallel()
	rig := answering(t)
	rig.say("one", "two")
	rig.clone("two")
	if err := rig.runner.SetMetadata(context.Background(), rig.id, map[string]string{"title": "A fork"}); err != nil {
		t.Fatal(err)
	}
	if info := rig.listed(); info.LastRun != nil || info.LastReply != "" {
		t.Errorf("the clone lists %+v and %q", info.LastRun, info.LastReply)
	}
	rig.say("three")
	rig.lastSaid("after a Run of its own", "re: three")
}

// While a Run goes the list names none, and a Run that was stopped has the
// last text the Model wrote in it.
func TestAStoppedRunListsTheTextItWrote(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	look := testkit.NewFakeTool("look", "seen")
	rig := newRewindRigWith(t, nil, look)
	rig.say("one")
	var during record.Info
	look.Handler = func(context.Context, models.ToolUse) (models.ToolResult, error) {
		during = rig.listed()
		cancel()
		return models.ToolResult{}, context.Canceled
	}
	if _, err := rig.runner.Run(ctx, host.RunRequest{SessionID: rig.id, Prompt: "two"}); err == nil {
		t.Fatal("the stopped Run gave no error")
	}
	if during.LastRun != nil || during.LastReply != "" {
		t.Errorf("while a Run goes the list says %+v and %q", during.LastRun, during.LastReply)
	}
	if info := rig.listed(); info.LastRun == nil || info.LastRun.Status != core.RunStatusCanceled || info.LastReply != "" {
		t.Errorf("the list says %+v and %q, want a canceled Run that wrote nothing", info.LastRun, info.LastReply)
	}
}

// A long reply is cut at a rune, with no white space at its ends.
func TestALongReplyIsCutInTheList(t *testing.T) {
	t.Parallel()
	rig := answering(t)
	rig.say(strings.Repeat("字", 2000))
	got := rig.listed().LastReply
	if !strings.HasPrefix(got, "re: 字") || !utf8.ValidString(got) || len(got) > 1000 || len(got) < 990 {
		t.Errorf("the list holds %d bytes of the reply, valid: %v", len(got), utf8.ValidString(got))
	}
}
