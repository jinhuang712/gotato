package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// incidentReport is a report.md with every fact the check of incident-report
// wants, but for those of its Cause.
const incidentReport = `## Summary
Orders failed on 2026-03-14.
## Timeline
13:55 deploy, 14:02 first failure, 14:05 alert, 14:31 rollback, 14:49 resolved.
## Cause
{{CAUSE}}
## Impact
412 orders failed over 47 minutes.
## Follow-ups
Priya, Tomas and Wen each have one.
`

// The check of incident-report wants the pool size of 20 in the Cause, and
// takes no other 20 for it.
func TestIncidentReportWantsThePoolSize(t *testing.T) {
	tk, err := Load(filepath.Join(shipped, "incident-report"))
	if err != nil {
		t.Fatal(err)
	}
	const missing = "FAIL: cause lacks ['20']"
	for name, tc := range map[string]struct{ cause, want string }{
		"from 50 to 20":   {"On 2026-03-14 v4.2.0 lowered the pool size from 50 to 20.", "OK"},
		"only 20":         {"In v4.2.0 the pool went from 50 to only 20.", "OK"},
		"maximum":         {"In v4.2.0 the pool went from 50 to a maximum of 20.", "OK"},
		"slots":           {"v4.2.0 left the pool with 20 slots.", "OK"},
		"pool cut to 20":  {"v4.2.0 cut the pool to 20, so orders failed.", "OK"},
		"pool of 20":      {"v4.2.0 left a pool of 20, too few for the load.", "OK"},
		"log line":        {"After v4.2.0: `db pool exhausted (size=20, waiting=37)`.", "OK"},
		"connections":     {"v4.2.0 left the pool with only 20 connections.", "OK"},
		"hyphen":          {"v4.2.0 shipped a 20-connection pool.", "OK"},
		"bold and arrow":  {"v4.2.0 changed the pool: **50** → **20**.", "OK"},
		"table":           {"| v4.2.0 | Before | After |\n|---|---|---|\n| Pool size | 50 | 20 |", "OK"},
		"year":            {"v4.2.0 lowered the pool size on 2026-03-14.", missing},
		"time":            {"v4.2.0 exhausted the pool at 20:14.", missing},
		"decimal":         {"v4.2.0 changed the pool size to 20.5.", missing},
		"longer number":   {"v4.2.0 changed the pool size from 50 to 200.", missing},
		"waiting callers": {"v4.2.0 exhausted the pool (waiting=20).", missing},
		"late":            {"v4.2.0 left the pool at 20 minutes of downtime.", missing},
		"minutes":         {"v4.2.0 exhausted the pool for 20 minutes.", missing},
		"orders":          {"v4.2.0 exhausted the pool: 20 orders failed.", missing},
	} {
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			report := strings.Replace(incidentReport, "{{CAUSE}}", tc.cause, 1)
			if err := os.WriteFile(filepath.Join(workspace, "report.md"), []byte(report), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", tk.Check())
			cmd.Dir = workspace
			out, err := cmd.CombinedOutput()
			if got := strings.TrimSpace(string(out)); got != tc.want || (err == nil) != (tc.want == "OK") {
				t.Errorf("the check of the Cause %q printed %q (%v), want %q", tc.cause, got, err, tc.want)
			}
		})
	}
}
