package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/runtime/profile"
)

// harness runs the CLI in-process against a temporary store.
type harness struct {
	t    *testing.T
	home string
	// agents are extra AgentProfiles the CLI registers beside echo and demo.
	agents []profile.AgentProfile
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return &harness{t: t, home: t.TempDir()}
}

// run runs one command and returns its exit code and what it wrote.
func (h *harness) run(args ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	getenv := func(key string) string {
		switch key {
		case "GOTATO_HOME":
			return h.home
		case "GOTATO_GATEWAY_CONFIG":
			return filepath.Join(h.home, "missing-gateway.yaml")
		}
		return ""
	}
	c := &cli{stdin: strings.NewReader(""), stdout: &out, stderr: &errOut, getenv: getenv, testAgents: h.agents}
	code = c.execute(args)
	return code, out.String(), errOut.String()
}

func (h *harness) mustJSON(out string, into any) {
	h.t.Helper()
	if err := json.Unmarshal([]byte(out), into); err != nil {
		h.t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
}

func (h *harness) ok(args ...string) string {
	h.t.Helper()
	code, out, errOut := h.run(args...)
	if code != ExitOK {
		h.t.Fatalf("%v exit %d\nstdout: %s\nstderr: %s", args, code, out, errOut)
	}
	return out
}

// newSession creates a Session, with any further flags of session create, and
// returns its ID.
func (h *harness) newSession(flags ...string) string {
	h.t.Helper()
	var created map[string]any
	h.mustJSON(h.ok(append([]string{"session", "create", "--json"}, flags...)...), &created)
	return jsonField[string](h.t, created, "id")
}

// jsonField returns m[key] as a T, and fails the test, naming what it got, when
// it is another type.
func jsonField[T any](t *testing.T, m map[string]any, key string) T {
	t.Helper()
	v, ok := m[key].(T)
	if !ok {
		t.Fatalf("field %q = %T, want %T", key, m[key], v)
	}
	return v
}
