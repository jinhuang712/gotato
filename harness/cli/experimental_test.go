package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestExperimentalConfigCommands(t *testing.T) {
	t.Parallel()
	var gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(contract.ExperimentalState{Flags: contract.ExperimentalFlags{Remember: true}})
	}))
	defer srv.Close()
	c := client.New(client.Config{BaseURL: srv.URL})

	if _, err := operate(t, c, nil, "config", "experimental"); err != nil || gotMethod != http.MethodGet {
		t.Fatalf("get default: method=%s err=%v", gotMethod, err)
	}
	if _, err := operate(t, c, nil, "config", "experimental", "get"); err != nil || gotMethod != http.MethodGet {
		t.Fatalf("get explicit: method=%s err=%v", gotMethod, err)
	}
	if _, err := operate(t, c, nil, "config", "experimental", "set", "remember", "true"); err != nil || gotMethod != http.MethodPost || !says(gotBody["remember"], true) {
		t.Fatalf("set true: method=%s body=%+v err=%v", gotMethod, gotBody, err)
	}
	if _, err := operate(t, c, nil, "config", "experimental", "set", "remember", "off"); err != nil || !says(gotBody["remember"], false) {
		t.Fatalf("set off: body=%+v err=%v", gotBody, err)
	}
	if _, err := operate(t, c, nil, "config", "experimental", "set", "unknown", "true"); !errors.Is(err, ErrUsage) {
		t.Fatalf("unknown flag err = %v, want ErrUsage", err)
	}
	if _, err := operate(t, c, nil, "config", "experimental", "set", "remember", "maybe"); !errors.Is(err, ErrUsage) {
		t.Fatalf("invalid bool err = %v, want ErrUsage", err)
	}
}
