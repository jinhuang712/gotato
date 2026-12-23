package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A flag left out keeps what the scenario has, a new name adds one, and
// removing a built-in one disables it, since it would be back otherwise.
func TestChangeAScenario(t *testing.T) {
	t.Parallel()
	var sent *contract.NamedScenario
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(contract.ScenarioList{Scenarios: []contract.NamedScenario{
				{Name: "review", BuiltIn: true, Model: "p/model", Effort: "low"},
				{Name: "search", BuiltIn: true, Disabled: true}, {Name: "translate", Effort: "low"},
			}})
			return
		}
		sent = new(contract.NamedScenario)
		if err := json.NewDecoder(r.Body).Decode(sent); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	c := client.New(client.Config{BaseURL: server.URL})
	for _, tc := range []struct {
		args []string
		want contract.NamedScenario
		fail string
	}{
		{args: []string{"set", "review", "--effort", "high"}, want: contract.NamedScenario{Name: "review", BuiltIn: true, Model: "p/model", Effort: "high"}},
		{args: []string{"set", "review", "--model", "", "--effort", ""}, want: contract.NamedScenario{Name: "review", BuiltIn: true}},
		{args: []string{"set", "search"}, want: contract.NamedScenario{Name: "search", BuiltIn: true}},
		{args: []string{"set", "new", "--context", "fork"}, want: contract.NamedScenario{Name: "new", Context: "fork"}},
		{args: []string{"remove", "search"}, want: contract.NamedScenario{Name: "search", Disabled: true}},
		{args: []string{"remove", "translate"}, want: contract.NamedScenario{Name: "translate"}},
		{args: []string{"set", "new"}, fail: "a new scenario needs --model"},
		{args: []string{"set", "review", "high"}, fail: "use gotato config scenarios set NAME"},
		{args: []string{"set", "review", "--bogus", "x"}, fail: "bogus"},
		{args: []string{"remove", "nothing"}, fail: "no scenario nothing"},
	} {
		sent = nil
		_, err := operate(t, c, nil, append([]string{"config", "scenarios"}, tc.args...)...)
		if tc.fail != "" {
			if err == nil || !strings.Contains(err.Error(), tc.fail) || sent != nil {
				t.Errorf("%q = %v, sent %+v, want it refused with %q", tc.args, err, sent, tc.fail)
			}
			continue
		}
		if err != nil || sent == nil || *sent != tc.want {
			t.Errorf("%q sent %+v (%v), want %+v", tc.args, sent, err, tc.want)
		}
	}
}

// Someone who knows the group and not its commands asks it for help.
func TestHelpOfTheScenarios(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	if code := (Command{}).Execute([]string{"config", "scenarios", "--help"}, strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	for _, want := range []string{"list", "set", "remove"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the help omits %s:\n%s", want, out.String())
		}
	}
}
