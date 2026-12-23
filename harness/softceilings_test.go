package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/softceiling"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// softCeilingsOf reads the soft ceilings, by model.
func (r *rig) softCeilingsOf(query string) (contract.SoftCeilings, map[string]contract.SoftCeiling) {
	r.t.Helper()
	var answer contract.SoftCeilings
	if status := r.do(http.MethodGet, contract.RouteSoftCeilings+query, nil, &answer); status != http.StatusOK {
		r.t.Fatalf("soft ceilings = %d", status)
	}
	byModel := map[string]contract.SoftCeiling{}
	for _, m := range answer.Models {
		byModel[m.Model] = m
	}
	return answer, byModel
}

// A Client reads the size in force of each model offered, states one, and
// takes it back; the rest of the models file stays as the person wrote it.
func TestAClientStatesAndTakesBackASoftCeiling(t *testing.T) {
	t.Parallel()
	const opus, haiku = "anthropic/claude-opus-5-5", "anthropic/claude-haiku-5-5"
	dir := t.TempDir()
	writeFile(t, dir, contract.ModelsFile, `{"default": {"model": "anthropic/claude-haiku-5-5"}, "soft_ceiling_tokens": {"gw/other": 7}}`)
	r := newRig(t, nil, func(cfg *testConfig) { cfg.GlobalDir, cfg.NewModel = dir, nil })
	if _, sizes := r.softCeilingsOf(""); sizes[opus] != (contract.SoftCeiling{Model: opus, Tokens: 400_000, HardTokens: 900_000}) || sizes[haiku].Tokens != 100_000 {
		t.Fatalf("sizes in force = %+v", sizes)
	}
	set := func(tokens int) {
		t.Helper()
		if status := r.do(http.MethodPost, contract.RouteSoftCeilings, contract.SetSoftCeiling{Model: opus, Tokens: tokens}, nil); status != http.StatusNoContent {
			t.Fatalf("set %d = %d", tokens, status)
		}
	}
	set(200_000)
	if _, sizes := r.softCeilingsOf(""); sizes[opus] != (contract.SoftCeiling{Model: opus, Tokens: 200_000, HardTokens: 900_000, Stated: true}) {
		t.Errorf("stated = %+v", sizes[opus])
	}
	set(-1)
	if _, sizes := r.softCeilingsOf(""); sizes[opus] != (contract.SoftCeiling{Model: opus, HardTokens: 900_000, Stated: true}) {
		t.Errorf("turned off = %+v", sizes[opus])
	}
	set(0)
	if _, sizes := r.softCeilingsOf(""); sizes[opus].Stated || sizes[opus].Tokens != 400_000 {
		t.Errorf("taken back = %+v", sizes[opus])
	}
	raw, err := os.ReadFile(filepath.Join(dir, contract.ModelsFile))
	if err != nil || !strings.Contains(string(raw), `"gw/other": 7`) || !strings.Contains(string(raw), "claude-haiku-5-5") || strings.Contains(string(raw), "opus") {
		t.Errorf("models file = %s, %v", raw, err)
	}
	if status := r.do(http.MethodPost, contract.RouteSoftCeilings, contract.SetSoftCeiling{Model: "no/model", Tokens: 1}, nil); status != http.StatusBadRequest {
		t.Errorf("a model no provider has = %d, want 400", status)
	}
}

// A suggestion is worked out from the stored Sessions, each read again only
// once it changed; a short one is not read at all.
func TestTheStoredSessionsSayWhatACompactionCosts(t *testing.T) {
	t.Parallel()
	usage := models.Usage{InputTokens: softceiling.LeastTokens, OutputTokens: 10, TotalTokens: softceiling.LeastTokens + 10}
	large := append(testkit.Script{{Kind: models.ModelEventKindUsage, Usage: usage}}, testkit.Text("done")...)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("short"), large), nil)
	short, long := r.create(t.TempDir()), r.create(t.TempDir())
	for _, s := range []contract.SessionInfo{short, long} {
		if status, code := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
			t.Fatalf("prompt = %d %s", status, code)
		}
		testkit.Eventually(t, "the run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	}
	answer, _ := r.softCeilingsOf("?suggest=true")
	if answer.Compactions != 0 || answer.NeedsCompactions != softceiling.NeedsCompactions {
		t.Errorf("answer = %+v", answer)
	}
	if _, read := r.h.worked.sessions[long.ID]; !read || len(r.h.worked.sessions) != 1 {
		t.Errorf("read %d Sessions, want the long one alone", len(r.h.worked.sessions))
	}
}

func TestEnsureProfileUsesLowestEffortForSegmentMerges(t *testing.T) {
	t.Parallel()
	const opus = "anthropic/claude-opus-5-5"
	dir := t.TempDir()
	var built []string
	r := newRig(t, nil, func(cfg *testConfig) {
		cfg.GlobalDir = dir
		cfg.NewModel = func(model, effort string) (models.Model, error) {
			built = append(built, model+"@"+effort)
			return testkit.NewFakeModel(testkit.Text("ok")), nil
		}
	})
	built = nil
	highName, err := r.h.ensureProfile(opus, "high")
	if err != nil {
		t.Fatalf("ensureProfile(high): %v", err)
	}
	if len(built) != 2 || built[0] != opus+"@high" || built[1] != opus+"@low" {
		t.Fatalf("built = %v, want [%s@high %s@low]", built, opus, opus)
	}
	if reg, ok := r.h.registered.lookup(highName); !ok || reg.mergeEffort != "low" || reg.mergeModel == nil {
		t.Fatalf("high profile merge = (%q, %v), want low non-nil", reg.mergeEffort, reg.mergeModel)
	}

	built = nil
	lowName, err := r.h.ensureProfile(opus, "low")
	if err != nil {
		t.Fatalf("ensureProfile(low): %v", err)
	}
	if len(built) != 1 || built[0] != opus+"@low" {
		t.Fatalf("built = %v, want [%s@low] only", built, opus)
	}
	if reg, ok := r.h.registered.lookup(lowName); !ok || reg.mergeEffort != "" || reg.mergeModel != nil {
		t.Fatalf("low profile merge = (%q, %v), want empty nil", reg.mergeEffort, reg.mergeModel)
	}
}
