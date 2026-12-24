package harness

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
)

// What a person writes to a Session they stopped takes the stop back at once,
// and then in the store, whether it starts a Run or joins one that still ends.
func TestAPersonsMessageTakesTheirStopBack(t *testing.T) {
	t.Parallel()
	for name, goes := range map[string]bool{"it starts a Run": false, "it joins a Run": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model, release := blocked(testkit.Text("ok"))
			defer release()
			r := newRig(t, model, nil)
			id := r.create(t.TempDir()).ID
			if goes {
				if status, code := r.prompt(id, contract.Prompt{Text: "work"}); status != http.StatusAccepted {
					t.Fatalf("prompt = %d %s", status, code)
				}
			}
			r.h.stopByPerson(t, id)
			r.h.keep(id, nil)
			if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
				t.Fatalf("after the stop the store says %q", got)
			}
			if status, sent := r.send(id, contract.MessageFollowUp, "go on"); status != http.StatusAccepted || sent.Queued != goes {
				t.Fatalf("message = %d %+v", status, sent)
			}
			if r.h.personStopped(t, id) {
				t.Error("the Session is still stopped here")
			}
			testkit.Eventually(t, "the store to say so", func() bool { return r.metadata(id)[contract.SessionHumanStopped] == "" })
		})
	}
}

// stopByPerson notes a person's stop of the Session, without its write.
func (h *Harness) stopByPerson(t *testing.T, id string) {
	t.Helper()
	if _, err := h.facts(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	h.sessions.note(id, map[string]string{contract.SessionHumanStopped: metadataTrue})
}

func (h *Harness) personStopped(t *testing.T, id string) bool {
	t.Helper()
	stopped, err := h.isHumanStopped(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return stopped
}

// A stop that the store did not take holds all the same, and is stored with the
// next thing that is.
func TestAStopTheStoreRefusedHolds(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	if _, err := r.h.readFacts(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if !r.h.personStopped(t, id) {
		t.Fatal("a read of the store took back the stop it was not told of")
	}
	if err := r.h.storeAllLeft(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Errorf("the store says %q after the end of the Daemon", got)
	}
}

// A person's message takes back a stop that no write has stored too: nothing
// stores it over the Run that the message started, or after it.
func TestAPersonsMessageTakesBackAStopTheStoreRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	if status, sent := r.send(id, contract.MessageFollowUp, "go on"); status != http.StatusAccepted || sent.Queued {
		t.Fatalf("message = %d %+v", status, sent)
	}
	testkit.Eventually(t, "the Run to end", func() bool { return !r.h.isAdmitted(id) })
	if r.h.personStopped(t, id) {
		t.Error("the Session is still stopped here")
	}
	if err := r.h.storeAllLeft(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != "" {
		t.Errorf("the store says %q after the person wrote", got)
	}
}

// Every metadata key of a Session that the contract names is known as the
// Harness's own, so no Client sets one and each fork treats it on purpose.
func TestTheHarnessKnowsEverySessionKey(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("contract/*.go")
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			spec, ok := node.(*ast.ValueSpec)
			if !ok || !strings.HasPrefix(spec.Names[0].Name, "Session") || len(spec.Values) != 1 {
				return true
			}
			value, ok := spec.Values[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			key, _ := strconv.Unquote(value.Value)
			if strings.HasPrefix(key, host.ReservedPrefix) {
				// The Runner writes it and keeps it from the callers.
				return true
			}
			named++
			if !isHarnessKey(key) {
				t.Errorf("%s is no key of the Harness", spec.Names[0].Name)
			}
			return true
		})
	}
	own := []string{scopeLeaseKey, retiredMCPTools, retiredRememberTool, retiredAgentMessage}
	if want := len(harnessKeys) - len(own); named != want {
		t.Errorf("the contract names %d keys, and the Harness knows %d of it beside its own %q", named, want, own)
	}
}
