package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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

// A trial's home states the soft ceiling beside what the person states, links
// their keys, leaves their sign-in out, and is removed without their keys.
func TestATrialHomeStatesTheSoftCeilingAndLinksTheKeys(t *testing.T) {
	from := personHome(t, map[string]string{
		keysFile:       "PROVIDER_KEY=k\n",
		modelsFile:     `{"default":"p/m","soft_ceiling_tokens":{"p/other":9}}`,
		"chatgpt.json": `{"tokens":"t"}`,
	})

	home, remove, err := trialHome(from, "p/m", 30000)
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

// With no models file and no keys file, the home states the soft ceiling
// alone; and a soft ceiling with no model is refused.
func TestATrialHomeOfAPersonWithNoFiles(t *testing.T) {
	home, remove, err := trialHome(t.TempDir(), "p/m", 12000)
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
	if _, _, err := trialHome(t.TempDir(), "", 12000); !errors.Is(err, errNoModel) {
		t.Errorf("no model: %v", err)
	}
}

// A models file that cannot be read as one fails the trial and leaves no home.
func TestATrialHomeRefusesABrokenModelsFile(t *testing.T) {
	for name, text := range map[string]string{"not JSON": `{`, "sizes of another form": `{"soft_ceiling_tokens":[1]}`} {
		if home, _, err := trialHome(personHome(t, map[string]string{modelsFile: text}), "p/m", 1); err == nil {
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
	if home, _ := saw(Job{Model: "p/m"}); home != from {
		t.Errorf("with no soft ceiling the command ran in %q", home)
	}
	if _, err := (&Gotato{Binary: bin}).Run(context.Background(), Job{Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Minute, SoftCeilingTokens: 1}); !errors.Is(err, errNoModel) {
		t.Errorf("a soft ceiling with no model: %v", err)
	}
}
