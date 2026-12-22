package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// Removing a built-in scenario disables it, since it would be back otherwise,
// and removing one of the person's takes it out of the file.
func TestRemoveScenario(t *testing.T) {
	t.Parallel()
	var sent contract.NamedScenario
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(contract.ScenarioList{Scenarios: []contract.NamedScenario{
				{Name: "search", BuiltIn: true}, {Name: "translate", Effort: "low"},
			}})
			return
		}
		sent = contract.NamedScenario{}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	c := client.New(client.Config{BaseURL: server.URL})
	for name, disabled := range map[string]bool{"search": true, "translate": false} {
		if _, err := configureScenarios(t.Context(), c, []string{"remove", name}); err != nil {
			t.Fatal(err)
		}
		if want := (contract.NamedScenario{Name: name, Disabled: disabled}); sent != want {
			t.Errorf("remove %s sent %+v, want %+v", name, sent, want)
		}
	}
	if _, err := configureScenarios(t.Context(), c, []string{"remove", "nothing"}); err == nil || !strings.Contains(err.Error(), "no scenario nothing") {
		t.Errorf("removing an unknown scenario = %v", err)
	}
}
