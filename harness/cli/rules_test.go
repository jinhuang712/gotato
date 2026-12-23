package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestRulesCommandsRouteToDaemon(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	var gotMethod, gotPath, gotQuery string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == contract.RouteRules:
			_ = json.NewEncoder(w).Encode(contract.AtomicRuleList{Rules: []contract.AtomicRuleInfo{{Slug: "no-emoji"}}})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_ = json.NewEncoder(w).Encode(contract.AtomicRuleInfo{Slug: "no-emoji", Enabled: true})
		}
	}))
	defer srv.Close()
	c := client.New(client.Config{BaseURL: srv.URL})
	ctx := context.Background()

	if _, err := rulesCommand(ctx, c, []string{"list", "--dir", ws}, nil); err != nil {
		t.Fatalf("rules list: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != contract.RouteRules || !strings.Contains(gotQuery, "workspace=") {
		t.Fatalf("list hit %s %s?%s", gotMethod, gotPath, gotQuery)
	}

	if _, err := rulesCommand(ctx, c, []string{"list", "--everywhere"}, nil); err != nil || gotPath != contract.RouteRules || gotQuery != "everywhere=true" {
		t.Fatalf("list --everywhere hit %s?%s, %v", gotPath, gotQuery, err)
	}

	if _, err := rulesCommand(ctx, c, []string{"set", "no-emoji", "--priority", "high", "--path", "**/*.go"}, strings.NewReader("No emoji.\n")); err != nil {
		t.Fatalf("rules set: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != contract.RouteRules || gotBody["slug"] != "no-emoji" || gotBody["body"] != "No emoji." {
		t.Fatalf("set hit %s %s body=%+v", gotMethod, gotPath, gotBody)
	}

	if _, err := rulesCommand(ctx, c, []string{"show", "no-emoji"}, nil); err != nil {
		t.Fatalf("rules show: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/daemon/v1/rules/no-emoji" || gotQuery != "scope=global" {
		t.Fatalf("show hit %s %s?%s", gotMethod, gotPath, gotQuery)
	}

	if _, err := rulesCommand(ctx, c, []string{"disable", "no-emoji"}, nil); err != nil {
		t.Fatalf("rules disable: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/daemon/v1/rules/no-emoji" || gotBody["enabled"] != false {
		t.Fatalf("disable hit %s %s body=%+v", gotMethod, gotPath, gotBody)
	}

	if _, err := rulesCommand(ctx, c, []string{"enable", "no-emoji"}, nil); err != nil {
		t.Fatalf("rules enable: %v", err)
	}
	if gotMethod != http.MethodPost || gotBody["enabled"] != true {
		t.Fatalf("enable hit %s body=%+v", gotMethod, gotBody)
	}

	if _, err := rulesCommand(ctx, c, []string{"delete", "no-emoji", "--revision", "rev1"}, nil); err != nil {
		t.Fatalf("rules delete: %v", err)
	}
	if gotMethod != http.MethodDelete || !strings.Contains(gotQuery, "revision=rev1") {
		t.Fatalf("delete hit %s %s?%s", gotMethod, gotPath, gotQuery)
	}

	// M13: Explicitly passed empty --revision or --dir must fail with ErrUsage (exit 2),
	// never silently dropping safeguards or falling back to global scope.
	for _, bad := range [][]string{
		{"delete", "no-emoji", "--revision", ""},
		{"set", "no-emoji", "--revision", "", "--body", "text"},
		{"delete", "no-emoji", "--dir", ""},
		{"show", "no-emoji", "--dir", ""},
		{"list", "--dir", ""},
		{"list", "--dir", ws, "--everywhere"},
	} {
		if _, err := rulesCommand(ctx, c, bad, nil); !errors.Is(err, ErrUsage) {
			t.Fatalf("rules %v err = %v, want ErrUsage", bad, err)
		}
	}
	// Client preserves explicit empty revision query parameter when non-nil.
	empty := ""
	if err := c.DeleteRule(ctx, contract.RuleScopeGlobal, "", "no-emoji", &empty); err != nil {
		t.Fatalf("DeleteRule empty ptr: %v", err)
	}
	if !strings.Contains(gotQuery, "revision=") {
		t.Fatalf("client dropped explicit empty revision parameter: query=%q", gotQuery)
	}
}

// Setting a rule that is there changes what the flags give, and keeps the rest:
// a rule turned off stays off, and one for some files stays so.
func TestRulesSetKeepsWhatIsLeftOut(t *testing.T) {
	t.Parallel()
	cur := contract.AtomicRuleInfo{Slug: "style", Description: "Go style", Priority: "low", Paths: []string{"*.go"}, Body: "Old.", Revision: "rev1"}
	var missing bool
	var saved contract.SaveRule
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && missing {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","message":"rules: not found"}`))
			return
		}
		saved = contract.SaveRule{}
		_ = json.NewDecoder(r.Body).Decode(&saved)
		_ = json.NewEncoder(w).Encode(cur)
	}))
	defer srv.Close()
	c := client.New(client.Config{BaseURL: srv.URL})
	yes, no, rev := true, false, "rev1"
	for name, tc := range map[string]struct {
		missing bool
		args    []string
		want    contract.SaveRule
	}{
		"the body alone": {args: []string{"--body", "New."},
			want: contract.SaveRule{Description: "Go style", Required: &no, Priority: "low", Enabled: &no, Paths: []string{"*.go"}, Body: "New.", ExpectedRevision: &rev}},
		"every part": {args: []string{"--body", "New.", "--enabled", "--required", "--priority", "high", "--path", "", "--description", ""},
			want: contract.SaveRule{Required: &yes, Priority: "high", Enabled: &yes, Body: "New.", ExpectedRevision: &rev}},
		"a new rule": {missing: true, args: []string{"--body", "New."},
			want: contract.SaveRule{Required: &yes, Priority: "normal", Enabled: &yes, Body: "New."}},
	} {
		missing = tc.missing
		tc.want.Scope, tc.want.Slug = contract.RuleScopeGlobal, "style"
		if _, err := rulesCommand(t.Context(), c, append([]string{"set", "style"}, tc.args...), nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(saved, tc.want) {
			t.Errorf("%s: saved %+v, want %+v", name, saved, tc.want)
		}
	}
}
