package harness

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// A spawn that gives a title names its Session by it, also one that starts from the
// history of a conversation the person named. One that gives none is named by its task.
func TestASpawnTitlesItsSession(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	d.completes(parent, contract.Prompt{Text: "remember 42"}, 1)
	d.do(http.MethodPost, path(contract.RouteTitle, parent), contract.Rename{Title: "My own name"}, nil)
	if by := d.metadata(parent)[contract.SessionTitleBy]; by != contract.TitleByPerson {
		t.Fatalf("the parent is titled by %q", by)
	}
	for name, tc := range map[string]struct {
		args contract.SpawnArgs
		want string
	}{
		"fresh":    {contract.SpawnArgs{Title: "Check the prices"}, "Check the prices"},
		"fork":     {contract.SpawnArgs{Title: " Check the store\n", Context: contract.SpawnContextFork}, "Check the store"},
		"too long": {contract.SpawnArgs{Title: strings.Repeat("word ", 20)}, strings.TrimSpace(strings.Repeat("word ", 12)) + titleMore},
		"none":     {contract.SpawnArgs{}, "Read price.go"},
	} {
		tc.args.Prompt = "Read price.go\nand look for a bug"
		child := d.spawn(parent, tc.args)
		if got := d.metadata(child); got[contract.SessionTitle] != tc.want || got[contract.SessionTitleBy] != "" {
			t.Errorf("%s: title = %q by %q, want %q by the Agent", name, got[contract.SessionTitle], got[contract.SessionTitleBy], tc.want)
		}
	}
}

// Each Session that a schedule starts has the title its spawn gave.
func TestAScheduleKeepsTheTitleOfItsSpawn(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	clock := &fakeClock{cur: time.Date(2026, 6, 15, 8, 50, 0, 0, time.UTC)}
	d.h.setClock(clock.now)
	parent := d.create(t.TempDir()).ID
	d.spawn(parent, contract.SpawnArgs{Title: "Check the site", Prompt: "Read the front page", After: "10m", Mode: contract.SpawnModeDetach})

	clock.set(clock.now().Add(11 * time.Minute))
	d.h.sched.poke()
	var child string
	testkit.Eventually(t, "the scheduled Session", func() bool {
		all, err := d.h.sched.list()
		if err != nil || len(all) != 1 {
			t.Fatalf("schedules = %+v, %v", all, err)
		}
		child = all[0].LastSessionID
		return child != ""
	})
	if got := d.metadata(child)[contract.SessionTitle]; got != "Check the site" {
		t.Errorf("title = %q", got)
	}
}
