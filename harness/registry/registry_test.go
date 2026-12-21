package registry

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func pin(t *testing.T, r *Registry, session models.SessionID, workspace string) (*Snapshot, func()) {
	t.Helper()
	snap, release, err := r.Pin(session, workspace)
	if err != nil {
		t.Fatalf("Pin: %v", err)
	}
	return snap, release
}

func TestPinReusesTheSnapshotWhenNothingChanged(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "rule")
	r := l.registry()
	first, release := pin(t, r, "s1", l.workspace)
	release()
	second, release := pin(t, r, "s1", l.workspace)
	defer release()
	if first != second {
		t.Error("Pin rebuilt a snapshot although no file changed")
	}
}

func TestPinRebuildsWhenAFileChanges(t *testing.T) {
	l := newLayout(t)
	rule := filepath.Join(l.workspace, "AGENTS.md")
	writeFile(t, rule, "one")
	r := l.registry()
	before := current(t, r, l.workspace)

	writeFile(t, rule, "two")
	touch(t, rule, 1)
	changed := current(t, r, l.workspace)
	if changed == before || changed.Hash == before.Hash {
		t.Fatal("a changed rule file kept the snapshot")
	}

	skill := filepath.Join(l.global, "skills", "new", "SKILL.md")
	writeFile(t, skill, skillFile("new", "A new skill", "body"))
	added := current(t, r, l.workspace)
	if added == changed {
		t.Fatal("a new skill kept the snapshot")
	}
	if _, ok := added.Skill("new"); !ok {
		t.Errorf("the new snapshot lacks the new skill")
	}

	if err := os.Remove(rule); err != nil {
		t.Fatal(err)
	}
	removed := current(t, r, l.workspace)
	if removed == added || len(removed.Rules) != 0 {
		t.Errorf("a removed rule file kept the snapshot: rules %+v", removed.Rules)
	}
}

func TestPinFromSeveralGoroutines(t *testing.T) {
	l := newLayout(t)
	rule := filepath.Join(l.workspace, "AGENTS.md")
	writeFile(t, rule, "rule")
	r := l.registry()
	const workers = 8
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			session := models.SessionID(string(rune('a' + i)))
			for step := range 20 {
				snap, release, err := r.Pin(session, l.workspace)
				if err != nil || snap == nil {
					t.Errorf("Pin: %v", err)
					return
				}
				if i == 0 && step%5 == 0 {
					at := time.Date(2030, 1, 1, 0, 0, step, 0, time.UTC)
					if err := os.WriteFile(rule, []byte("rule changed"), 0o644); err != nil {
						t.Error(err)
					}
					if err := os.Chtimes(rule, at, at); err != nil {
						t.Error(err)
					}
				}
				_ = r.Pinned(session)
				release()
			}
		})
	}
	wg.Wait()
	for i := range workers {
		if r.Pinned(models.SessionID(string(rune('a'+i)))) != nil {
			t.Errorf("a released Session is still pinned")
		}
	}
}

func TestTheContextBuilderSetsThePinnedInstruction(t *testing.T) {
	l := newLayout(t)
	writeFile(t, filepath.Join(l.workspace, "AGENTS.md"), "workspace rule")
	r := l.registry()
	model := testkit.NewFakeModel(testkit.Text("done"))
	ctx := context.Background()
	s, err := core.NewSession(ctx, core.WithModel(model), core.WithInstruction("own instruction"),
		core.WithContextBuilder(r.ContextBuilder()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()

	if _, err := s.Prompt(ctx, models.UserMessage("no pin")); err != nil {
		t.Fatal(err)
	}
	request, _ := model.LastRequest()
	if request.SystemInstructions != "own instruction\n\n"+core.TagsSentence {
		t.Errorf("unpinned system = %q, want the Session's own", request.SystemInstructions)
	}

	snap, release := pin(t, r, s.ID(), l.workspace)
	defer release()
	if _, err := s.Prompt(ctx, models.UserMessage("pinned")); err != nil {
		t.Fatal(err)
	}
	request, _ = model.LastRequest()
	if request.SystemInstructions != snap.Instruction+"\n\n"+core.TagsSentence {
		t.Errorf("pinned system =\n%s\nwant global static instruction:\n%s", request.SystemInstructions, snap.Instruction+"\n\n"+core.TagsSentence)
	}
	if len(request.Messages) != 3 {
		t.Errorf("messages = %d, want the full history of 3", len(request.Messages))
	}
}

func TestContextBuilderIsIdenticalAcrossWorkspaces(t *testing.T) {
	l1 := newLayout(t)
	l2 := newLayout(t)
	writeFile(t, filepath.Join(l1.workspace, "AGENTS.md"), "workspace one rule")
	writeFile(t, filepath.Join(l2.workspace, "AGENTS.md"), "completely different rule")
	writeFile(t, filepath.Join(l2.workspace, ".gotato", "skills", "extra", "SKILL.md"), skillFile("extra", "Extra skill", "body"))
	r := l1.registry()
	ctx := context.Background()
	runIn := func(ws string) string {
		model := testkit.NewFakeModel(testkit.Text("ok"))
		s, err := core.NewSession(ctx, core.WithModel(model), core.WithContextBuilder(r.ContextBuilder()))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close(ctx) }()
		_, release := pin(t, r, s.ID(), ws)
		defer release()
		if _, err := s.Prompt(ctx, models.UserMessage("hi")); err != nil {
			t.Fatal(err)
		}
		req, _ := model.LastRequest()
		return req.SystemInstructions
	}
	if a, b := runIn(l1.workspace), runIn(l2.workspace); a != b {
		t.Fatalf("SystemInstructions differed across workspaces:\n%s\n---\n%s", a, b)
	}
}

func TestContextBuilderHoistsOpeningWorkspaceContext(t *testing.T) {
	l := newLayout(t)
	r := l.registry()
	wsNotice := models.Message{
		Role:   models.RoleNotice,
		Notice: &models.NoticeInfo{Kind: contract.NoticeWorkspaceContext},
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: "<workspace>\n" + l.workspace + "\n</workspace>"}},
	}
	built, err := r.ContextBuilder().Build(context.Background(), core.ContextSnapshot{
		Messages: []models.Message{models.UserMessage("hello"), wsNotice},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(built.Messages) != 2 || built.Messages[0].Role != models.RoleNotice || models.TextOf(built.Messages[1]) != "hello" {
		t.Fatalf("hoisted messages = %+v, want [workspace_context, user]", built.Messages)
	}

	seg := models.Message{
		Role:  models.RoleUser,
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "<segment>summary</segment>", Metadata: map[string]string{core.MetaTag: "segment"}}},
	}
	compacted, err := r.ContextBuilder().Build(context.Background(), core.ContextSnapshot{
		Messages: []models.Message{seg, wsNotice},
	})
	if err != nil {
		t.Fatalf("Build compacted: %v", err)
	}
	if compacted.Messages[0].Role != models.RoleUser || compacted.Messages[1].Role != models.RoleNotice {
		t.Fatalf("compacted segment was reordered: %+v", compacted.Messages)
	}
}
