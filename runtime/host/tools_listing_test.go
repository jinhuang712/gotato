package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The Tools of an Agent's PickSources are listed and switched by ID as those of
// its ToolSources are, and a switched-off one is neither found nor run.
func TestAToolOfAPickSourceIsListedAndSwitchedByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	send := testkit.NewFakeTool("send", "sent")
	model := testkit.NewFakeModel(pickOf("send"), callOf("send"), testkit.Text("done"))
	runner, _ := newRunner(t, profile.AgentProfile{Name: "a", Model: model, PickSources: []core.ToolSource{toolList{send}}})
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", s.ID} {
		entries, err := runner.Tools(ctx, "a", id)
		if entry, ok := entryOf(entries, "send"); err != nil || !ok || !entry.Active {
			t.Fatalf("Tools(%q) = %+v, %v; want send, active", id, entries, err)
		}
	}
	if entry, err := runner.SetToolActive(ctx, s.ID, "send", false); err != nil || entry.Active || entry.Spec.ID != "send" {
		t.Fatalf("SetToolActive off = %+v, %v", entry, err)
	}
	entries, err := runner.Tools(ctx, "a", s.ID)
	if entry, ok := entryOf(entries, "send"); err != nil || !ok || entry.Active {
		t.Fatalf("Tools after the switch = %+v, %v; want send, switched off", entries, err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "send it"}); err != nil {
		t.Fatal(err)
	}
	assertOffTool(t, model.Requests(), "send")
	if send.Calls() != 0 {
		t.Errorf("send ran %d times", send.Calls())
	}
}

// twoToolSet is a ToolSet of a read tool and a write tool.
type twoToolSet struct{}

func (twoToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "files"} }

func (twoToolSet) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{
		models.ToolWithEffect(testkit.NewFakeTool("read", "contents"), models.ToolEffectRead),
		models.ToolWithEffect(testkit.NewFakeTool("write", "done"), models.ToolEffectWriteLocal),
	}, nil
}

// downToolSet never resolves.
type downToolSet struct{}

func (downToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "crm"} }

func (downToolSet) Tools(context.Context) ([]models.Tool, error) {
	return nil, errors.New("crm is down")
}

// requireToolSetsListed fails the test unless entries show the two tools of
// "files" as switched on, "crm" as unavailable, and pick and call.
func requireToolSetsListed(t *testing.T, entries []host.ToolEntry) {
	t.Helper()
	for _, want := range []string{"files.read", "files.write"} {
		entry, ok := entryOf(entries, want)
		if !ok || entry.ToolSet != "files" || !entry.Active {
			t.Fatalf("%s = %+v, %v; want an active files tool", want, entry, ok)
		}
	}
	if entry, _ := entryOf(entries, "files.write"); entry.Spec.Effect != models.ToolEffectWriteLocal {
		t.Fatalf("files.write effect = %q", entry.Spec.Effect)
	}
	if crm, ok := entryOf(entries, "crm"); !ok || !crm.Unavailable {
		t.Fatalf("crm = %+v, %v; want unavailable", crm, ok)
	}
	for _, want := range []string{models.PickToolName, models.CallToolName} {
		if _, ok := entryOf(entries, want); !ok {
			t.Fatalf("%s is not listed", want)
		}
	}
}

// requireUnlistedToolsRefused fails the test unless switching an unknown name,
// or a name in the ToolSet that is down, is refused.
func requireUnlistedToolsRefused(t *testing.T, runner *host.Runner, id string) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []string{"files.nope", "crm.lookup"} {
		if _, err := runner.SetToolActive(ctx, id, bad, false); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Fatalf("SetToolActive(%s) = %v, want invalid argument", bad, err)
		}
	}
	if _, err := runner.SetToolActive(ctx, id, "crm.lookup", false); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("crm.lookup error = %v, want it to say unavailable", err)
	}
}

// A Session's tools can be listed and switched by ID for the tools of a
// ToolSet too: the listing says which are switched off,
// the switch is the metadata fact every instance reads, and a ToolSet that is
// down is shown as unavailable.
func TestAToolOfAToolSetIsListedAndSwitchedByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	model := testkit.NewFakeModel(pickOf("files.write"), testkit.Text("picked"))
	agent := profile.AgentProfile{Name: "a", Model: model, ToolSets: []profile.ToolSet{{Set: twoToolSet{}}, {Set: downToolSet{}}}}
	runner, err := host.New(host.Config{Store: st, Profiles: registry(t, agent), DefaultAgent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	id := s.ID

	// Before anything: both tools are listed and on; crm is unavailable.
	entries, err := runner.Tools(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	requireToolSetsListed(t, entries)

	// Switch a ToolSet tool off by its ID.
	entry, err := runner.SetToolActive(ctx, id, "files.read", false)
	if err != nil || entry.Active || entry.ToolSet != "files" {
		t.Fatalf("SetToolActive off = %+v, %v", entry, err)
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := rec.Get(metaToolKeyPrefix + "files.read"); v != "inactive" {
		t.Fatalf("metadata = %q, want inactive", v)
	}
	requireUnlistedToolsRefused(t, runner, id)

	// A Run picks files.write; the catalog the model read leaves files.read out.
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	for _, request := range model.Requests() {
		for _, spec := range request.Tools {
			if spec.ID == models.PickToolName && strings.Contains(spec.Description, "files.read") {
				t.Fatalf("the catalog lists the switched-off files.read: %s", spec.Description)
			}
		}
	}

	// Another Runner on the same store reads the same facts.
	other, err := host.New(host.Config{Store: st, Profiles: registry(t, agent), DefaultAgent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	entries, err = other.Tools(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := entryOf(entries, "files.read")
	write, _ := entryOf(entries, "files.write")
	if read.Active || !write.Active {
		t.Fatalf("after the Run: read = %+v, write = %+v", read, write)
	}

	// A switched-off tool can be named again to switch it on.
	entry, err = other.SetToolActive(ctx, id, "files.read", true)
	if err != nil || !entry.Active {
		t.Fatalf("SetToolActive on = %+v, %v", entry, err)
	}
	entries, _ = other.Tools(ctx, "", id)
	if read, _ := entryOf(entries, "files.read"); !read.Active {
		t.Fatalf("files.read = %+v, want active", read)
	}
}
