package task

import (
	"encoding/json"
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
		for i, p := range tk.Prompts {
			if strings.Contains(strings.ToLower(p), "check.sh") {
				t.Errorf("%s: prompt %d names the check", tk.ID, i+1)
			}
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

// A task that is written wrong is refused.
func TestLoadRefusesABadTask(t *testing.T) {
	cases := map[string]string{
		"empty prompt":           `{"id":"t","limit_seconds":1,"prompts":["a"," "]}`,
		"no prompt":              `{"id":"t","limit_seconds":1}`,
		"no limit":               `{"id":"t","prompts":["a"]}`,
		"another id":             `{"id":"u","limit_seconds":1,"prompts":["a"]}`,
		"bad pattern":            `{"id":"t","limit_seconds":1,"prompts":["a"],"counts":[{"name":"c","args":"("}]}`,
		"repeated name":          `{"id":"t","limit_seconds":1,"prompts":["a"],"counts":[{"name":"c"},{"name":"c"}]}`,
		"unknown status":         `{"id":"t","limit_seconds":1,"prompts":["a"],"counts":[{"name":"c","status":"fail"}]}`,
		"unknown field":          `{"id":"t","limit_seconds":1,"prompts":["a"],"limit":5}`,
		"a soft ceiling below 0": `{"id":"t","limit_seconds":1,"prompts":["a"],"soft_ceiling_tokens":-1}`,
	}
	for name, spec := range cases {
		if _, err := Load(writeTask(t, "t", spec)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// A task named by a relative folder keeps an absolute one, since its check runs
// in the workspace.
func TestATaskFromARelativeFolderFindsItsCheck(t *testing.T) {
	dir := writeTask(t, "t", `{"id":"t","limit_seconds":1,"prompts":["a"]}`)
	t.Chdir(filepath.Dir(dir))
	tk, err := Load("t")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(tk.Check()) || !filepath.IsAbs(tk.Files()) {
		t.Errorf("the check is %s and the files are %s", tk.Check(), tk.Files())
	}
}

// A task states the soft ceiling its conversation compacts past, or none.
func TestATaskStatesItsSoftCeiling(t *testing.T) {
	for spec, want := range map[string]int{
		`{"id":"t","limit_seconds":1,"prompts":["a"],"soft_ceiling_tokens":30000}`: 30000,
		`{"id":"t","limit_seconds":1,"prompts":["a"]}`:                             0,
	} {
		tk, err := Load(writeTask(t, "t", spec))
		if err != nil || tk.SoftCeilingTokens != want {
			t.Errorf("%s: soft ceiling %d, %v", spec, tk.SoftCeilingTokens, err)
		}
	}
}

// A task of several prompts loads with its prompts in order.
func TestSeveralPromptsLoadInOrder(t *testing.T) {
	tk, err := Load(writeTask(t, "t", `{"id":"t","limit_seconds":1,"prompts":["a","b","c"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(tk.Prompts, ",") != "a,b,c" {
		t.Errorf("prompts = %v", tk.Prompts)
	}
}

// TestLoadExpandsMCPConfig checks the shipped fixture and path escaping.
func TestLoadExpandsMCPConfig(t *testing.T) {
	shippedDir := filepath.Join(shipped, "ask-an-mcp-server")
	for name, dir := range map[string]string{"shipped": shippedDir, "escaped": mcpTaskWithEscapedPath(t, shippedDir)} {
		t.Run(name, func(t *testing.T) {
			tk, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			want, err := filepath.Abs(filepath.Join(dir, "server.py"))
			if err != nil {
				t.Fatal(err)
			}
			raw := tk.MCPConfig()
			var config struct {
				MCPServers map[string]struct {
					Command string
					Args    []string
				}
			}
			if err := json.Unmarshal(raw, &config); err != nil {
				t.Fatal(err)
			}
			vault := config.MCPServers["vault"]
			if vault.Command != "python3" || len(vault.Args) != 1 || vault.Args[0] != want {
				t.Errorf("vault = %+v, want python3 with %q", vault, want)
			}
			raw[0] = '!'
			if tk.MCPConfig()[0] == '!' {
				t.Error("modifying the returned MCP configuration changed the task")
			}
			if name == "shipped" && (len(tk.Counts) == 0 || tk.Counts[0].Tool != "pick") {
				t.Errorf("ask-an-mcp-server first count = %+v, want tool=pick", tk.Counts)
			}
		})
	}
}

// mcpTaskWithEscapedPath copies the configuration to a path needing JSON escapes.
func mcpTaskWithEscapedPath(t *testing.T, from string) string {
	t.Helper()
	dir := writeTask(t, "escaped", `{"id":"escaped","limit_seconds":1,"prompts":["a"]}`)
	escaped := filepath.Join(filepath.Dir(dir), `a"b`, filepath.Base(dir))
	if err := os.MkdirAll(filepath.Dir(escaped), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, escaped); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(from, mcpFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escaped, mcpFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return escaped
}

// TestLoadRefusesInvalidMCPConfig checks JSON syntax and the required object.
func TestLoadRefusesInvalidMCPConfig(t *testing.T) {
	dir := writeTask(t, "t", `{"id":"t","limit_seconds":1,"prompts":["a"]}`)
	tk, err := Load(dir)
	if err != nil || tk.MCPConfig() != nil {
		t.Fatalf("task without MCP configuration: %s, %v", tk.MCPConfig(), err)
	}
	for _, raw := range []string{`{`, `[]`, `null`, `{}`, `{"mcpServers":null}`, `{"mcpServers":[]}`} {
		if err := os.WriteFile(filepath.Join(dir, mcpFile), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), mcpFile) {
			t.Errorf("loading %s gave %v, want an MCP configuration error", raw, err)
		}
	}
}
