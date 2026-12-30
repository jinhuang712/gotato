package accounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// read reads a file of the configuration directory.
func read(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Saving a key connects its provider and keeps the key file's other lines,
// its comments and its mode; saving again replaces the line; removing it
// disconnects the provider.
func TestSetKeyKeepsTheOtherLines(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.KeyFile, "# my keys\nOTHER=1\nDEEPSEEK_API_KEY=old\n\nexport PATH=x\n")
	if err := a.SetKey("deepseek", " made-up-1 "); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, contract.KeyFile), "# my keys\nOTHER=1\nDEEPSEEK_API_KEY=made-up-1\n\nexport PATH=x\n"; got != want {
		t.Errorf("key file = %q, want %q", got, want)
	}
	if err := a.SetKey("anthropic", "made-up-2"); err != nil {
		t.Fatal(err)
	}
	if got := connected(setupIn(testCatalog(), dir, env{}.get)); !slices.Equal(got, []string{"anthropic", "deepseek"}) {
		t.Errorf("connected = %v, want both", got)
	}
	info, err := os.Stat(filepath.Join(dir, contract.KeyFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode = %v %v, want 0600", info.Mode().Perm(), err)
	}
	if err := a.RemoveKey("deepseek"); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, contract.KeyFile), "# my keys\nOTHER=1\n\nexport PATH=x\nANTHROPIC_API_KEY=made-up-2\n"; got != want {
		t.Errorf("after the removal the key file = %q, want %q", got, want)
	}
	if got := connected(setupIn(testCatalog(), dir, env{}.get)); !slices.Equal(got, []string{"anthropic"}) {
		t.Errorf("connected = %v, want anthropic", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("the directory holds %v, want only the key file and the lock", entries)
	}
}

// A key file made by the writer lives in a directory only the person can
// read, and a key of two lines or for a provider that has no variable to hold
// it is refused.
func TestSetKeyMakesAPrivateFileAndRefusesBadInput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gotato")
	a := accountsIn(t, dir)
	if err := a.SetKey("deepseek", "made-up"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("directory mode = %v %v", info.Mode().Perm(), err)
	}
	write(t, dir, contract.ModelsFile, `{"providers": {"odd": {"key": "A KEY", "wire": "openai-chat-completions", "endpoint": "https://odd.test"},
	  "bare": {"wire": "openai-chat-completions", "endpoint": "https://bare.test"}}}`)
	for _, bad := range [][2]string{{"deepseek", "one\nB=two"}, {"deepseek", "  "}, {"odd", "x"}, {"bare", "x"}} {
		if err := a.SetKey(bad[0], bad[1]); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("SetKey(%q, %q) = %v, want it refused", bad[0], bad[1], err)
		}
	}
	if err := a.SetKey("nobody", "x"); !models.IsCode(err, models.CodeNotFound) {
		t.Errorf("the key of an unknown provider = %v, want not found", err)
	}
	if got := read(t, dir, contract.KeyFile); got != "DEEPSEEK_API_KEY=made-up\n" {
		t.Errorf("key file = %q", got)
	}
}

// A removed key disconnects its provider and a saved one is the one in use,
// whichever of the provider's variables the person wrote theirs under. What the
// environment sets counts before the key file, so a change that it would undo
// is refused with the name of its variable, and changes nothing.
func TestAChangedKeyIsTheKeyInUse(t *testing.T) {
	const set = "CHOSEN"
	for _, tc := range []struct {
		name, file string
		env        env
		change     func(a *Accounts) error
		refused    string
		key        string
	}{
		{"removed under a second name", "SECOND_KEY=k\nFIRST_KEY=j\n", nil, func(a *Accounts) error { return a.RemoveKey("two") }, "", ""},
		{"saved over a second name", "SECOND_KEY=k\n", nil, func(a *Accounts) error { return a.SetKey("two", set) }, "", set},
		{"saved beside the environment's second", "", env{"SECOND_KEY": "e"}, func(a *Accounts) error { return a.SetKey("two", set) }, "", set},
		{"saved under the environment's", "FIRST_KEY=k\n", env{"FIRST_KEY": "e"}, func(a *Accounts) error { return a.SetKey("two", set) }, "FIRST_KEY", "e"},
		{"removed under the environment's", "FIRST_KEY=k\n", env{"SECOND_KEY": "e"}, func(a *Accounts) error { return a.RemoveKey("two") }, "SECOND_KEY", "k"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, contract.KeyFile, tc.file)
			write(t, dir, contract.ModelsFile, `{"providers": {"two": {"env": ["FIRST_KEY", "SECOND_KEY"], "wire": "openai-chat-completions", "endpoint": "https://two.test"}}}`)
			a := New(Config{Dir: dir, Getenv: tc.env.get, CatalogDir: t.TempDir()})
			err := tc.change(a)
			if tc.refused == "" && err != nil || tc.refused != "" && (!models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), tc.refused+" is set in the environment")) {
				t.Errorf("err = %v, want a refusal that names %q", err, tc.refused)
			}
			if got := a.files.read().keys.of("FIRST_KEY", "SECOND_KEY"); got != tc.key {
				t.Errorf("the key in use = %q, want %q", got, tc.key)
			}
			if got := read(t, dir, contract.KeyFile); tc.refused != "" && got != tc.file {
				t.Errorf("a refused change wrote the key file: %q", got)
			}
		})
	}
}

// Showing, hiding and choosing the default change only those keys of the
// models file: the person's own providers and keys the window does not
// know stay.
func TestChoicesKeepThePersonsProviders(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	write(t, dir, contract.ModelsFile, `{"theme_note": "mine", "providers": {"gw": {"wire": "openai-chat-completions",
	  "endpoint": "https://gw.test/v1", "key": "GW_KEY", "extra": true, "models": {"m": {}}}}}`)
	now := func() *setup { return setupIn(testCatalog(), dir, env{}.get) }
	if err := a.ShowModel(contract.ShowModel{Model: "anthropic/a5", Shown: false}); err != nil {
		t.Fatal(err)
	}
	if got := ids(now().offered()); !slices.Equal(got, []string{"anthropic/a4", "anthropic/a3", "anthropic/a2"}) {
		t.Errorf("offered after hiding a5 = %v", got)
	}
	if err := a.SetDefault("anthropic/a1"); err != nil {
		t.Fatal(err)
	}
	s := now()
	if s.chosen.Model != "anthropic/a1" || s.chosen.Effort != "high" || !s.shows("anthropic/a1") {
		t.Errorf("default = %+v, shown %v", s.chosen, s.shows("anthropic/a1"))
	}
	var doc map[string]map[string]any
	_ = json.Unmarshal([]byte(read(t, dir, contract.ModelsFile)), &struct{ Providers *map[string]map[string]any }{&doc})
	if extra, _ := doc["gw"]["extra"].(bool); !extra || doc["gw"]["key"] != "GW_KEY" {
		t.Errorf("the person's provider became %v", doc["gw"])
	}
	var top map[string]any
	_ = json.Unmarshal([]byte(read(t, dir, contract.ModelsFile)), &top)
	if top["theme_note"] != "mine" {
		t.Errorf("an unknown key was lost: %v", top)
	}
	if err := a.ShowModel(contract.ShowModel{Model: "nobody/none", Shown: true}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("showing an unknown model = %v, want it refused", err)
	}
}

// The last model shown is not hidden, since no list means the newest of each
// provider: with models of an unconnected provider beside it as without. The
// others can be hidden, and one that is not shown is no last one.
func TestTheLastShownModelStays(t *testing.T) {
	for _, tc := range []struct {
		name, show, hide string
		refused          bool
		want             []string
	}{
		{"alone", `["anthropic/a1"]`, "anthropic/a1", true, []string{"anthropic/a1"}},
		{"beside an unconnected one", `["deepseek/deepseek-flash", "anthropic/a1"]`, "anthropic/a1", true, []string{"anthropic/a1"}},
		{"beside another", `["anthropic/a1", "anthropic/a2"]`, "anthropic/a1", false, []string{"anthropic/a2"}},
		{"of a list that offers none", `["deepseek/deepseek-flash"]`, "anthropic/a5", false, []string{"anthropic/a4", "anthropic/a3", "anthropic/a2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			a := accountsIn(t, dir)
			write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
			write(t, dir, contract.ModelsFile, `{"show": `+tc.show+`}`)
			err := a.ShowModel(contract.ShowModel{Model: tc.hide})
			if models.IsCode(err, models.CodeInvalidArgument) != tc.refused || !tc.refused && err != nil {
				t.Errorf("hiding %s = %v, want refused %v", tc.hide, err, tc.refused)
			}
			if got := ids(a.Catalog().Models); !slices.Equal(got, tc.want) {
				t.Errorf("offered = %v, want %v", got, tc.want)
			}
		})
	}
}

// The default is not hidden, since a Client looks it up among the models
// offered; once another one is the default it is.
func TestTheDefaultModelStaysShown(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	if err := a.SetDefault("anthropic/a5"); err != nil {
		t.Fatal(err)
	}
	hide := contract.ShowModel{Model: "anthropic/a5"}
	if err := a.ShowModel(hide); !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), "default") {
		t.Errorf("hiding the default = %v, want a refusal that says so", err)
	}
	if now := a.Catalog(); !slices.Contains(ids(now.Models), now.DefaultModel) {
		t.Errorf("the default %s is not among the models offered: %v", now.DefaultModel, ids(now.Models))
	}
	if err := a.SetDefault("anthropic/a4"); err != nil {
		t.Fatal(err)
	}
	if err := a.ShowModel(hide); err != nil || a.read().shows(hide.Model) {
		t.Errorf("hiding what is no longer the default = %v, shown %v", err, a.read().shows(hide.Model))
	}
}

// A new default changes the model and the effort alone: what else the person
// wrote there stays as written, and an effort the model does not take goes.
func TestSetDefaultKeepsTheKeysBesideIt(t *testing.T) {
	for _, tc := range []struct{ model, want string }{
		{"anthropic/a4", `{"note": "a & b",  "model":"anthropic/a4", "effort": "low", "n" : [1,2]}`},
		{"deepseek/deepseek-flash", `{"note": "a & b",  "model":"deepseek/deepseek-flash", "n" : [1,2]}`},
	} {
		t.Run(tc.model, func(t *testing.T) {
			dir := t.TempDir()
			a := accountsIn(t, dir)
			write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\nDEEPSEEK_API_KEY=k\n")
			file := func(stated string) string {
				return `{"show": ["anthropic/a5","anthropic/a4", "deepseek/deepseek-flash"], "default": ` + stated + "}\n"
			}
			write(t, dir, contract.ModelsFile, file(`{"note": "a & b",  "model":"anthropic/a5", "effort": "low", "n" : [1,2]}`))
			if err := a.SetDefault(tc.model); err != nil {
				t.Fatal(err)
			}
			if got, want := read(t, dir, contract.ModelsFile), file(tc.want); got != want {
				t.Errorf("models file:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestSetDefaultRejectsAShadowedEdit(t *testing.T) {
	for _, raw := range []string{
		`{"default":{"model":"anthropic/a5","Model":"anthropic/a3"}}`,
		`{"default":{"model":"anthropic/a5"},"Default":{"model":"anthropic/a3"}}`,
		`{"default":{"model":"anthropic/a5","Effort":"low"}}`,
	} {
		dir := t.TempDir()
		a := accountsIn(t, dir)
		write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\nDEEPSEEK_API_KEY=k\n")
		write(t, dir, contract.ModelsFile, raw)
		if err := a.SetDefault("deepseek/deepseek-flash"); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Errorf("setting a shadowed default in %s returned %v", raw, err)
		}
		if got := read(t, dir, contract.ModelsFile); got != raw {
			t.Errorf("refused edit changed %s to %s", raw, got)
		}
	}
}

// A models file that does not parse is never written over.
func TestABrokenModelsFileIsKept(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.ModelsFile, `{"default": `)
	if _, err := a.AddProvider(contract.NewProvider{ID: "deepseek"}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("AddProvider on a broken file = %v, want it refused", err)
	}
	if got := read(t, dir, contract.ModelsFile); got != `{"default": ` {
		t.Errorf("the broken file became %q", got)
	}
}

// A change leaves the text of the models file around it as the person wrote it:
// the order, the spacing, and a key they wrote inside a scenario.
func TestAChangeLeavesTheModelsFileAsWritten(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	const before = `{
  "scenarios": {
    "reading": {"effort": "high", "my_note": "a & b", "description": "long files"},
    "b": { "context": "fork" }
  },
  "providers": {"gw": {"endpoint": "https://gw.test/v1?a=1&b=2"}},
`
	write(t, dir, contract.ModelsFile, before+"  \"default\": {\"model\": \"x/y\"}\n}\n")
	set := func(name string, c contract.Scenario) {
		t.Helper()
		if err := a.SetScenario(contract.NamedScenario{Name: name, Scenario: c}); err != nil {
			t.Fatal(err)
		}
	}
	set("reading", contract.Scenario{Context: "fork", Description: "long files"})
	want := strings.Replace(before, `{"effort": "high", "my_note": "a & b", "description": "long files"}`,
		`{"my_note": "a & b", "description": "long files", "context": "fork"}`, 1) + "  \"default\": {\"model\": \"x/y\"}\n}\n"
	if got := read(t, dir, contract.ModelsFile); got != want {
		t.Errorf("models file:\n%s\nwant:\n%s", got, want)
	}
	// A scenario that states nothing goes, and the key with the last one.
	set("reading", contract.Scenario{})
	set("b", contract.Scenario{})
	if got := read(t, dir, contract.ModelsFile); strings.Contains(got, "scenarios") || !strings.Contains(got, `?a=1&b=2`) {
		t.Errorf("models file after the scenarios went:\n%s", got)
	}
}

// Changes made at once lose none.
func TestChangesAtOnceLoseNone(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	hidden := []string{"anthropic/a5", "anthropic/a4", "anthropic/a3"}
	var own []string
	for _, id := range hidden {
		name := strings.TrimPrefix(id, "anthropic/")
		own = append(own, `"own-`+name+`": {"key": "`+strings.ToUpper(name)+`_KEY", "wire": "openai-chat-completions", "endpoint": "https://own.test"}`)
	}
	write(t, dir, contract.ModelsFile, `{"providers": {`+strings.Join(own, ", ")+`}}`)
	var wg sync.WaitGroup
	for _, id := range hidden {
		wg.Go(func() {
			if err := a.ShowModel(contract.ShowModel{Model: id}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := a.SetKey("own-"+strings.TrimPrefix(id, "anthropic/"), "made-up"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s := setupIn(testCatalog(), dir, env{}.get)
	for _, id := range hidden {
		if s.shows(id) {
			t.Errorf("%s is shown again", id)
		}
	}
	if keys := strings.Count(read(t, dir, contract.KeyFile), "\n"); keys != 1+len(hidden) {
		t.Errorf("the key file holds %d keys, want %d", keys, 1+len(hidden))
	}
}

// Adding a catalog's provider names it, as added, and a provider of one's
// own joins the providers with its models.
func TestAddProvider(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	if _, err := a.AddProvider(contract.NewProvider{ID: "deepseek"}); err != nil {
		t.Fatal(err)
	}
	own := contract.NewProvider{Name: "Own", Wire: "openai-chat-completions", Endpoint: "https://own.test/v1/chat/completions", KeyVariable: "OWN_KEY"}
	if _, err := a.AddProvider(own); err != nil {
		t.Fatal(err)
	}
	s := setupIn(testCatalog(), dir, env{"OWN_KEY": "k"}.get)
	added := map[string]bool{}
	for _, p := range s.infos() {
		added[p.ID] = p.Added
	}
	if !added["deepseek"] || added["anthropic"] || !added["own"] {
		t.Errorf("added = %v", added)
	}
	if p, ok := s.provider("own"); !ok || !p.Connected() || p.KeyVariable() != "OWN_KEY" {
		t.Errorf("own = %+v %v", s.info(p), ok)
	}
}

// A key variable that no key could be written to is refused where a provider is
// added, and is a problem of a models file that names it.
func TestAKeyVariableIsOneAKeyCanBeWrittenTo(t *testing.T) {
	dir := t.TempDir()
	a := accountsIn(t, dir)
	own := contract.NewProvider{Name: "Own", Wire: "openai-chat-completions", Endpoint: "https://own.test/v1", KeyVariable: "MY-KEY"}
	if _, err := a.AddProvider(own); !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), `"MY-KEY"`) {
		t.Errorf("AddProvider = %v, want the variable refused", err)
	}
	write(t, dir, contract.ModelsFile, `{"providers": {"gw": {"key": "MY-KEY", "wire": "openai-chat-completions", "endpoint": "https://gw.test/v1"}}}`)
	if got := a.Catalog().Problems; len(got) != 1 || !strings.Contains(got[0].Why, `"MY-KEY"`) {
		t.Errorf("problems = %q, want one that names the variable", got)
	}
}

// A change is judged by the file it changes: of two providers of one name added
// at once, the second is refused.
func TestAProviderAddedAtOnceIsAddedOnce(t *testing.T) {
	a := accountsIn(t, t.TempDir())
	own := contract.NewProvider{Name: "Own", Wire: "openai-chat-completions", Endpoint: "https://own.test/v1"}
	var added atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := a.AddProvider(own); err == nil {
				added.Add(1)
			}
		})
	}
	wg.Wait()
	if got := added.Load(); got != 1 {
		t.Errorf("%d of the adds went through, want 1", got)
	}
}

// ids are the IDs of models.
func ids(list []contract.ModelInfo) []string {
	out := make([]string, len(list))
	for i, m := range list {
		out[i] = m.ID
	}
	return out
}
