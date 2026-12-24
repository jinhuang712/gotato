package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorJSON(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	out := h.ok("doctor", "--json")
	var report doctorReport
	h.mustJSON(out, &report)
	if !report.OK || report.Version != Version || len(report.Checks) < 4 {
		t.Fatalf("report = %+v", report)
	}
}

func TestForkIsIndependent(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var first runOutcome
	h.mustJSON(h.ok("run", "--json", "root"), &first)
	var fork map[string]any
	h.mustJSON(h.ok("session", "fork", first.SessionID, "--json"), &fork)
	if fork["parent_id"] != first.SessionID || fork["id"] == first.SessionID || int(jsonField[float64](t, fork, "messages")) != 2 {
		t.Fatalf("fork = %v", fork)
	}
	h.ok("run", "--session", jsonField[string](t, fork, "id"), "--quiet", "branch")
	var parent map[string]any
	h.mustJSON(h.ok("session", "show", first.SessionID, "--json"), &parent)
	if messages, _ := parent["messages"].([]any); len(messages) != 2 {
		t.Fatalf("parent mutated by fork run: %d", len(messages))
	}
}

func TestVersionAndEmptyEventsJSON(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, out, _ := h.run("version", "--json")
	if code != ExitOK {
		t.Fatalf("version exit = %d", code)
	}
	var version map[string]any
	h.mustJSON(out, &version)
	if version["version"] != Version {
		t.Fatalf("version json = %v", version)
	}

	code, out, _ = h.run("events", "--session", h.newSession(), "--json")
	if code != ExitOK {
		t.Fatalf("events exit = %d", code)
	}
	// A Session nobody ran holds the Events that made it, and no Run's.
	var recorded []struct {
		Kind string `json:"kind"`
	}
	h.mustJSON(out, &recorded)
	if len(recorded) == 0 || recorded[0].Kind != "session_created" {
		t.Fatalf("events json = %q, want a Record that opens with session_created", out)
	}
	for _, event := range recorded {
		if strings.HasPrefix(event.Kind, "run_") {
			t.Fatalf("a Session nobody ran holds %s: %q", event.Kind, out)
		}
	}
}

func TestSessionDelete(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	id := h.newSession()
	var result struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	h.mustJSON(h.ok("session", "delete", id, "--json"), &result)
	if result.ID != id || !result.Deleted {
		t.Fatalf("delete = %+v", result)
	}
	if code, _, _ := h.run("session", "show", id, "--json"); code != ExitNotFound {
		t.Fatalf("show after delete exit = %d", code)
	}
}

// TestCommandsLeaveNoLivenessRow: a command removes the Liveness row of the
// Runner it built when it ends, so the store does not keep a row for every
// command that ever ran.
func TestCommandsLeaveNoLivenessRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var outcome runOutcome
	h.mustJSON(h.ok("run", "--json", "hello"), &outcome)
	h.ok("run", "--json", "--session", outcome.SessionID, "again")
	h.ok("session", "create", "--json")
	rows, err := filepath.Glob(filepath.Join(h.home, "sessions", ".instances", "*.json"))
	if err != nil || len(rows) != 0 {
		t.Fatalf("liveness rows left behind = %v, %v", rows, err)
	}
}

// TestBinaryScenario builds the real binary and drives it through a shell-like
// sequence, so the process boundary (stdout/stderr split, exit code) is
// exercised too.
func TestBinaryScenario(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("short mode")
	}
	bin := filepath.Join(t.TempDir(), "gotato")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := t.TempDir()
	runBin := func(args ...string) (int, string, string) {
		cmd := exec.Command(bin, args...)
		cmd.Env = append(cmd.Environ(), "GOTATO_HOME="+home, "GOTATO_GATEWAY_CONFIG="+filepath.Join(home, "none.yaml"))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, stdout.String(), stderr.String()
	}
	code, out, errOut := runBin("run", "--json", "--model", "demo", "use-tool")
	if code != 0 {
		t.Fatalf("run exit %d: %s", code, errOut)
	}
	if errOut != "" {
		t.Fatalf("machine mode must keep stderr empty on success, got %q", errOut)
	}
	var outcome runOutcome
	if err := json.Unmarshal([]byte(out), &outcome); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = runBin("session", "show", "missing")
	if code != ExitNotFound || !strings.Contains(errOut, "no such Session") {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
	code, out, _ = runBin("doctor", "--json")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("doctor exit=%d out=%s", code, out)
	}
}
