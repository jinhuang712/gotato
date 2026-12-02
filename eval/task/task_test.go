package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// shipped is the folder of the tasks this module ships.
const shipped = "../tasks"

// Every shipped task loads, is in a suite, and has a check that fails on its
// untouched files, so that no check passes without the Agent's work.
func TestEveryShippedTaskLoadsAndItsCheckFailsUntouched(t *testing.T) {
	tasks, err := LoadAll(shipped)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 {
		t.Fatal("no task shipped")
	}
	for _, tk := range tasks {
		if len(tk.Suites) == 0 || tk.Purpose == "" {
			t.Errorf("%s: no suite or no purpose", tk.ID)
		}
		workspace := t.TempDir()
		if err := os.CopyFS(workspace, os.DirFS(tk.Files())); err != nil {
			t.Fatal(err)
		}
		check, err := filepath.Abs(tk.Check())
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", check)
		cmd.Dir = workspace
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("%s: the check passes on the untouched files:\n%s", tk.ID, out)
		}
	}
}

// The smoke suite's tasks keep their check out of the workspace and do not
// name it in their prompt.
func TestTheCheckStaysOutOfTheWorkspace(t *testing.T) {
	tasks, err := LoadAll(shipped)
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		if _, err := os.Stat(filepath.Join(tk.Files(), "check.sh")); err == nil {
			t.Errorf("%s: check.sh is in files/", tk.ID)
		}
		if strings.Contains(strings.ToLower(tk.Prompts[0]), "check.sh") {
			t.Errorf("%s: the prompt names the check", tk.ID)
		}
	}
}

// writeTask writes a task folder named id with spec as its task.json.
func writeTask(t *testing.T, id, spec string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "task.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "check.sh"), []byte("exit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A task that this stage cannot run, or that is written wrong, is refused
// with a reason.
func TestLoadRefusesABadTask(t *testing.T) {
	cases := map[string]string{
		"two prompts":   `{"id":"t","limit_seconds":1,"prompts":["a","b"]}`,
		"no prompt":     `{"id":"t","limit_seconds":1}`,
		"no limit":      `{"id":"t","prompts":["a"]}`,
		"another id":    `{"id":"u","limit_seconds":1,"prompts":["a"]}`,
		"bad pattern":   `{"id":"t","limit_seconds":1,"prompts":["a"],"counts":[{"name":"c","args":"("}]}`,
		"repeated name": `{"id":"t","limit_seconds":1,"prompts":["a"],"counts":[{"name":"c"},{"name":"c"}]}`,
	}
	for name, spec := range cases {
		if _, err := Load(writeTask(t, "t", spec)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	_, err := Load(writeTask(t, "t", cases["two prompts"]))
	if err == nil || !strings.Contains(err.Error(), "one prompt") {
		t.Errorf("two prompts: %v, want an error that says this stage runs one", err)
	}
}
