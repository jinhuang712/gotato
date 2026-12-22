package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// personHome writes a home whose configuration folder holds files, by name.
func personHome(t *testing.T, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, configFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

// statedIn reads the models file of home: its soft ceilings, and the rest.
func statedIn(t *testing.T, home string) (sizes map[string]int, rest map[string]json.RawMessage) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, configFolder, modelsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rest); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rest[softCeilings], &sizes); err != nil {
		t.Fatal(err)
	}
	return sizes, rest
}

// TestATrialHomeStatesTheSoftCeilingAndLinksTheKeys checks model settings,
// key linking, sign-in isolation and cleanup.
func TestATrialHomeStatesTheSoftCeilingAndLinksTheKeys(t *testing.T) {
	from := personHome(t, map[string]string{
		keysFile:       "PROVIDER_KEY=k\n",
		modelsFile:     `{"default":"p/m","soft_ceiling_tokens":{"p/other":9}}`,
		"chatgpt.json": `{"tokens":"t"}`,
	})

	home, remove, err := trialHome(from, Job{Model: "p/m", SoftCeilingTokens: 30000})
	if err != nil {
		t.Fatal(err)
	}
	sizes, rest := statedIn(t, home)
	if sizes["p/m"] != 30000 || sizes["p/other"] != 9 || string(rest["default"]) != `"p/m"` {
		t.Errorf("the models file states %v beside %s", sizes, rest["default"])
	}
	keys := filepath.Join(from, configFolder, keysFile)
	if target, err := os.Readlink(filepath.Join(home, configFolder, keysFile)); err != nil || target != keys {
		t.Errorf("the keys are linked to %q, %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(home, configFolder, "chatgpt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the sign-in is in the trial's home: %v", err)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the home is still there: %v", err)
	}
	if raw, err := os.ReadFile(keys); err != nil || string(raw) != "PROVIDER_KEY=k\n" {
		t.Errorf("the person's keys read %q, %v", raw, err)
	}
}

// TestATrialHomeOfAPersonWithNoFiles checks that a model alone suffices.
func TestATrialHomeOfAPersonWithNoFiles(t *testing.T) {
	home, remove, err := trialHome(t.TempDir(), Job{Model: "p/m", SoftCeilingTokens: 12000})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remove() }()
	sizes, rest := statedIn(t, home)
	if len(sizes) != 1 || sizes["p/m"] != 12000 || len(rest) != 1 {
		t.Errorf("the models file states %v among %d settings", sizes, len(rest))
	}
	if _, err := os.Lstat(filepath.Join(home, configFolder, keysFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a link to keys that are not there: %v", err)
	}
	if _, _, err := trialHome(t.TempDir(), Job{SoftCeilingTokens: 12000}); !errors.Is(err, errNoModel) {
		t.Errorf("no model: %v", err)
	}
}

// A window is stated for the Job's model alone, beside what the person states
// of it, of its provider and of others.
func TestATrialHomeStatesTheWindow(t *testing.T) {
	from := personHome(t, map[string]string{modelsFile: `{"providers":{"p":{"name":"P","models":{"m":{"window":9,"output":7},"other":{"window":5}}}}}`})
	for _, tc := range []struct {
		from  string
		model string
		want  string
	}{
		{from, "p/m", `{"providers":{"p":{"models":{"m":{"output":7,"window":128000},"other":{"window":5}},"name":"P"}}}`},
		{t.TempDir(), "p/vendor/m", `{"providers":{"p":{"models":{"vendor/m":{"window":128000}}}}}`},
		{personHome(t, map[string]string{modelsFile: `{"providers":null}`}), "p/m", `{"providers":{"p":{"models":{"m":{"window":128000}}}}}`},
	} {
		home, remove, err := trialHome(tc.from, Job{Model: tc.model, WindowTokens: 128000})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(home, configFolder, modelsFile))
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := json.Compact(&got, raw); err != nil || got.String() != tc.want {
			t.Errorf("%s: the models file states %s (%v), want %s", tc.model, got.String(), err, tc.want)
		}
		if err := remove(); err != nil {
			t.Error(err)
		}
	}
	if _, _, err := trialHome(t.TempDir(), Job{WindowTokens: 128000}); !errors.Is(err, errNoModel) {
		t.Errorf("no model: %v", err)
	}
}

// TestATrialHomeRefusesABrokenModelsFile checks invalid JSON and soft ceilings.
func TestATrialHomeRefusesABrokenModelsFile(t *testing.T) {
	for name, text := range map[string]string{"not JSON": `{`, "sizes of another form": `{"soft_ceiling_tokens":[1]}`} {
		if home, _, err := trialHome(personHome(t, map[string]string{modelsFile: text}), Job{Model: "p/m", SoftCeilingTokens: 1}); err == nil {
			t.Errorf("%s: built %s", name, home)
		}
	}
}

// A Job with a soft ceiling runs the command in a home that states it, and the
// home is gone once the command has run; a Job with none keeps the home.
func TestGotatoRunsASoftCeilingInAHomeOfItsOwn(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	from := personHome(t, map[string]string{keysFile: "PROVIDER_KEY=k\n"})
	t.Setenv(homeVariable, from)
	bin := fakeBinary(t, `cat "$EVENTS_FIXTURE"; echo "$HOME" >&2; cat "$HOME/.config/gotato/models.json" "$HOME/.config/gotato/env" >&2`)
	saw := func(job Job) (home, rest string) {
		t.Helper()
		job.Prompts, job.Dir, job.OutDir, job.Limit = []string{"do it"}, t.TempDir(), t.TempDir(), time.Minute
		if _, err := (&Gotato{Binary: bin}).Run(context.Background(), job); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(job.OutDir, stderrFile))
		if err != nil {
			t.Fatal(err)
		}
		home, rest, _ = strings.Cut(string(raw), "\n")
		return home, rest
	}

	home, rest := saw(Job{Model: "p/m", SoftCeilingTokens: 30000})
	if home == from || !strings.Contains(rest, `"p/m": 30000`) || !strings.Contains(rest, "PROVIDER_KEY=k") {
		t.Errorf("the command ran in %q and read %q", home, rest)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the trial's home is still there: %v", err)
	}
	if home, rest := saw(Job{Model: "p/m"}); home == from || !strings.Contains(rest, "PROVIDER_KEY=k") {
		t.Errorf("with no soft ceiling the command ran in %q and read %q", home, rest)
	}
	if home, _ := saw(Job{Model: "chatgpt/m"}); home != from {
		t.Errorf("on a sign-in the command ran in %q, away from its tokens", home)
	}
	if _, err := (&Gotato{Binary: bin}).Run(context.Background(), Job{Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Minute, SoftCeilingTokens: 1}); !errors.Is(err, errNoModel) {
		t.Errorf("a soft ceiling with no model: %v", err)
	}
}

// TestMCPConfigAloneUsesATrialHome checks a Job without a model or soft ceiling.
func TestMCPConfigAloneUsesATrialHome(t *testing.T) {
	const config = `{"mcpServers":{}}`
	const settings = `{"default":"p/m"}`
	from := personHome(t, map[string]string{modelsFile: settings, keysFile: "PROVIDER_KEY=k\n", mcpFile: "personal MCP config"})
	t.Setenv(homeVariable, from)
	cmd := exec.Command("/bin/sh")
	cmd.Env = os.Environ()
	remove, err := inTrialHome(cmd, Job{MCPConfig: []byte(config)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remove() }()
	home := homeIn(cmd.Env)
	if home == "" || home == from {
		t.Fatalf("trial HOME = %q, want a separate home", home)
	}
	wantConfigFile(t, home, mcpFile, config)
	wantConfigFile(t, home, modelsFile, settings)
	wantKeys := filepath.Join(from, configFolder, keysFile)
	if got, err := os.Readlink(filepath.Join(home, configFolder, keysFile)); err != nil || got != wantKeys {
		t.Errorf("trial keys link = %q, %v, want %q", got, err, wantKeys)
	}
	wantConfigFile(t, from, mcpFile, "personal MCP config")
}

// TestMCPConfigCoexistsWithASoftCeiling checks both overrides in one home.
func TestMCPConfigCoexistsWithASoftCeiling(t *testing.T) {
	const config = `{"mcpServers":{}}`
	job := Job{Model: "p/m", SoftCeilingTokens: 30000, MCPConfig: []byte(config)}
	from := t.TempDir()
	home, remove, err := trialHome(from, job)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remove() }()
	wantConfigFile(t, home, mcpFile, config)
	if sizes, _ := statedIn(t, home); sizes[job.Model] != job.SoftCeilingTokens {
		t.Errorf("soft ceilings = %v, want %s at %d", sizes, job.Model, job.SoftCeilingTokens)
	}
	job.Model = ""
	if _, _, err := trialHome(from, job); !errors.Is(err, errNoModel) {
		t.Errorf("soft ceiling and MCP configuration without model = %v, want %v", err, errNoModel)
	}
}

// TestMCPConfigNeedsNoPersonalFiles checks a home backed by environment keys.
func TestMCPConfigNeedsNoPersonalFiles(t *testing.T) {
	const config = `{"mcpServers":{}}`
	home, remove, err := trialHome(t.TempDir(), Job{MCPConfig: []byte(config)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remove() }()
	wantConfigFile(t, home, mcpFile, config)
	for _, name := range []string{modelsFile, keysFile} {
		if _, err := os.Lstat(filepath.Join(home, configFolder, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: got %v, want missing file", name, err)
		}
	}
}

func homeIn(env []string) string {
	for _, entry := range env {
		if home, ok := strings.CutPrefix(entry, homeVariable+"="); ok {
			return home
		}
	}
	return ""
}

func wantConfigFile(t *testing.T, home, name, want string) {
	t.Helper()
	path := filepath.Join(home, configFolder, name)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
		t.Errorf("%s = %q, %v, want %q", path, raw, err, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%s: info = %v, %v, want mode 0600", path, info, err)
	}
}
