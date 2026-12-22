package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

func TestSessionWorkspaceAndUnboundFlag(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var gotPath string
	var gotReq contract.SetSessionWorkspace
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotReq = contract.SetSessionWorkspace{}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		_ = json.NewEncoder(w).Encode(contract.SessionInfo{ID: "s-1", Workspace: gotReq.Workspace})
	}))
	defer srv.Close()
	c := client.New(client.Config{BaseURL: srv.URL})
	ctx := context.Background()

	if _, err := sessionWorkspace(ctx, c, "s-1", []string{"--cd", dir}); err != nil {
		t.Fatalf("sessionWorkspace --cd: %v", err)
	}
	if gotPath != "/daemon/v1/sessions/s-1/workspace" || gotReq.Workspace == "" || gotReq.Detach {
		t.Fatalf("assign got path=%s req=%+v", gotPath, gotReq)
	}

	if _, err := sessionWorkspace(ctx, c, "s-1", []string{"--detach"}); err != nil {
		t.Fatalf("sessionWorkspace --detach: %v", err)
	}
	if !gotReq.Detach || gotReq.Workspace != "" {
		t.Fatalf("detach got req=%+v", gotReq)
	}

	if _, err := sessionWorkspace(ctx, c, "s-1", nil); !errors.Is(err, ErrUsage) {
		t.Fatalf("missing flags err = %v, want ErrUsage", err)
	}
	if _, err := sessionWorkspace(ctx, c, "s-1", []string{"--cd", dir, "--detach"}); !errors.Is(err, ErrUsage) {
		t.Fatalf("conflicting flags err = %v, want ErrUsage", err)
	}

	// --unbound separates local file attachment resolution from Session workspace ("").
	notePath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(notePath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts, err := parseOptions([]string{"--unbound", "-f", notePath, "hello"})
	if err != nil {
		t.Fatalf("parseOptions --unbound: %v", err)
	}
	if !opts.unbound || opts.workspace != "" || len(opts.attachments) != 1 {
		t.Fatalf("unbound options = %+v", opts)
	}
	if _, err := parseOptions([]string{"--unbound", "--cd", dir, "hello"}); !errors.Is(err, ErrUsage) {
		t.Fatalf("--unbound --cd err = %v, want ErrUsage", err)
	}
}

func TestContinueForkUnboundSelectsDirParentAndWorkspaceHelpIsRequired(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var forkedFrom string
	var gotFork contract.Fork
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == contract.RouteSessions:
			_ = json.NewEncoder(w).Encode(contract.SessionList{Sessions: []contract.SessionInfo{
				{ID: "unbound-session", Workspace: ""},
				{ID: "dir-session", Workspace: dir},
			}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/fork"):
			forkedFrom = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/daemon/v1/sessions/"), "/fork")
			_ = json.NewDecoder(r.Body).Decode(&gotFork)
			_ = json.NewEncoder(w).Encode(contract.SessionInfo{ID: "child-unbound", Workspace: ""})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/stream"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: stream\ndata: {\"head\":0}\n\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// M12: --continue --fork --unbound must pick the directory's latest session, not an unrelated unbound one.
	c := client.New(client.Config{BaseURL: srv.URL})
	o := options{dir: dir, workspace: "", cont: true, fork: true, unbound: true}
	id, _, err := sessionFor(context.Background(), c, o.workspace, o)
	if err != nil {
		t.Fatalf("sessionFor: %v", err)
	}
	if id != "child-unbound" || forkedFrom != "dir-session" || !gotFork.DetachWorkspace {
		t.Fatalf("forked id=%q from=%q req=%+v, want child-unbound from dir-session with DetachWorkspace=true", id, forkedFrom, gotFork)
	}

	// L4: session workspace help advertises required_one and (--cd DIR | --detach).
	var out, errs bytes.Buffer
	if code := (Command{}).Execute([]string{"session", "workspace", "--help", "--json"}, failingReader{}, &out, &errs); code != 0 {
		t.Fatalf("help exit = %d, stderr=%s", code, errs.String())
	}
	if !strings.Contains(out.String(), "(--cd DIR | --detach)") || !strings.Contains(out.String(), `"required_one"`) {
		t.Fatalf("session workspace help missing required choice:\n%s", out.String())
	}
}
