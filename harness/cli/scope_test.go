package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
