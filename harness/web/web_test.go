package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// rig is a Web whose every request, whatever host it names, reaches the
// handlers of a test by that host.
type rig struct {
	t       *testing.T
	web     *Web
	dir     string
	scratch string
	hosts   map[string]http.HandlerFunc
	keys    map[string]string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, dir: t.TempDir(), scratch: t.TempDir(), hosts: map[string]http.HandlerFunc{}, keys: map[string]string{}}
	r.web = New(Config{
		Dir: r.dir,
		Key: func(variable string) string { return r.keys[variable] },
		Keep: func(_ context.Context, _ models.SessionID, kind, ending string, content []byte) (contract.KeptFile, error) {
			path := filepath.Join(r.scratch, kind+"-1"+ending)
			return contract.KeptFile{Ref: path}, os.WriteFile(path, content, 0o600)
		},
		Transport: r,
	})
	return r
}

// RoundTrip implements http.RoundTripper.
func (r *rig) RoundTrip(request *http.Request) (*http.Response, error) {
	handler, ok := r.hosts[request.URL.Host]
	if !ok {
		r.t.Errorf("a request went to %s", request.URL.Host)
		handler = http.NotFound
	}
	if request.Body == nil {
		request.Body = http.NoBody // As a server gives a request with no body.
	}
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	response := recorder.Result()
	response.Request = request
	return response, nil
}

// file writes the person's web file.
func (r *rig) file(content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, contract.WebFile), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// call runs a tool and returns the text of its result.
func (r *rig) call(id string, args any, status models.ToolResultStatus) string {
	r.t.Helper()
	result, err := r.execute(context.Background(), id, args)
	if err != nil {
		r.t.Fatalf("%s: %v", id, err)
	}
	var text strings.Builder
	for _, part := range result.Content {
		text.WriteString(part.Text)
	}
	if result.Status != status {
		r.t.Fatalf("%s: status %q, want %q:\n%s", id, result.Status, status, text.String())
	}
	return text.String()
}

func (r *rig) execute(ctx context.Context, id string, args any) (models.ToolResult, error) {
	r.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, tool := range r.web.Tools() {
		if tool.Spec().ID == id {
			return tool.Execute(ctx, models.ToolUse{SessionID: "s", CallID: "c", ToolID: id, Arguments: raw}, nil)
		}
	}
	r.t.Fatalf("no tool %q", id)
	return models.ToolResult{}, nil
}

// wants fails the test when text lacks one of parts.
func wants(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("the result lacks %q:\n%s", part, text)
		}
	}
}

// lacks fails the test when text holds one of parts.
func lacks(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(text, part) {
			t.Errorf("the result holds %q:\n%s", part, text)
		}
	}
}

// The limits a description names are the ones the code holds to.
func TestTheDescriptionsNameTheLimits(t *testing.T) {
	const kib = 1024
	if limit := fmt.Sprintf("up to %d pages", maxPages); !strings.Contains(searchDescription, limit) {
		t.Errorf("%q does not name %q", searchDescription, limit)
	}
	if limit := fmt.Sprintf("%d KiB", pageBytes/kib); !strings.Contains(fetchDescription, limit) {
		t.Errorf("%q does not name %q", fetchDescription, limit)
	}
}
