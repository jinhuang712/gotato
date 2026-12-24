package accounts

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// testCatalog has two providers: one on the Anthropic wire with five models
// and one on Chat Completions.
func testCatalog() catalog.Catalog {
	models := map[string]catalog.Model{}
	for i, name := range []string{"a1", "a2", "a3", "a4", "a5"} {
		models[name] = catalog.Model{Name: strings.ToUpper(name), Window: 1000 * (i + 1), Released: "2026-0" + string(rune('1'+i)) + "-01",
			Efforts: []string{"low", "high"}}
	}
	return catalog.Catalog{Providers: map[string]catalog.Provider{
		"anthropic": {Name: "Anthropic", Env: []string{"ANTHROPIC_API_KEY"}, Wire: catalog.WireAnthropicMessages,
			Endpoint: "https://api.anthropic.test/v1/messages", Models: models},
		"deepseek": {Name: "DeepSeek", Env: []string{"DEEPSEEK_API_KEY"}, Wire: catalog.WireChatCompletions,
			Endpoint: "https://api.deepseek.test/chat/completions", Models: map[string]catalog.Model{"deepseek-flash": {Name: "DeepSeek Flash", Window: 64000}}},
	}}
}

// env is an environment of the names it holds.
type env map[string]string

func (e env) get(name string) string { return e[name] }

// write writes a file of the configuration directory.
func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setupIn is the setup of the files of dir over the catalog of src.
func setupIn(src catalog.Source, dir string, getenv func(string) string) *setup {
	return newSetup(src, filesIn(dir, getenv).read(), defaultAPI)
}

// accountsIn are the Accounts of dir over testCatalog.
func accountsIn(t *testing.T, dir string) *Accounts {
	t.Helper()
	raw, err := json.Marshal(testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	kept := t.TempDir()
	write(t, kept, catalog.FileName, string(raw))
	return New(Config{Dir: dir, Getenv: env{}.get, CatalogDir: kept})
}

// connected are the IDs of the connected providers.
func connected(s *setup) []string {
	var ids []string
	for _, p := range s.infos() {
		if p.Connected {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// A key in the key file connects its provider, as one in the environment
// does; with none, nothing is connected and nothing is offered.
func TestAKeyConnectsItsProvider(t *testing.T) {
	dir := t.TempDir()
	if s := setupIn(testCatalog(), dir, env{}.get); s.connected() || len(s.offered()) != 0 || s.chosen.Model != "" {
		t.Errorf("with no key: connected %v, offered %v, default %+v", connected(s), s.offered(), s.chosen)
	}
	write(t, dir, contract.KeyFile, "# keys\nDEEPSEEK_API_KEY = from-file\n")
	s := setupIn(testCatalog(), dir, env{}.get)
	if got := connected(s); !slices.Equal(got, []string{"deepseek"}) {
		t.Errorf("connected = %v, want deepseek", got)
	}
	if s.chosen.Model != "deepseek/deepseek-flash" || s.chosen.Effort != "" {
		t.Errorf("default = %+v, want deepseek/deepseek-flash with no effort", s.chosen)
	}
	s = setupIn(testCatalog(), dir, env{"ANTHROPIC_API_KEY": "from-env"}.get)
	if got := connected(s); !slices.Equal(got, []string{"anthropic", "deepseek"}) {
		t.Errorf("connected = %v, want both", got)
	}
	var ids []string
	for _, m := range s.offered() {
		ids = append(ids, m.ID)
	}
	want := []string{"anthropic/a5", "anthropic/a4", "anthropic/a3", "anthropic/a2", "deepseek/deepseek-flash"}
	if !slices.Equal(ids, want) {
		t.Errorf("offered = %v, want the 4 newest of each, newest first: %v", ids, want)
	}
	if s.chosen.Model != "anthropic/a5" || s.chosen.Effort != "high" {
		t.Errorf("default = %+v, want anthropic/a5 high", s.chosen)
	}
}

// The models file adds a provider, puts a fact over one the catalog has,
// names the models offered and the default.
func TestTheModelsFileStatesTheChoices(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "MY_GATEWAY_KEY=k1\nANTHROPIC_API_KEY=k2\n")
	write(t, dir, contract.ModelsFile, `{
	  "default": {"model": "my-gateway/big", "effort": "low"},
	  "show": ["anthropic/a1", "my-gateway/big", "deepseek/deepseek-flash", "nobody/none"],
	  "providers": {
	    "anthropic": {"endpoint": "https://proxy.test/v1/messages", "models": {"a1": {"window": 9000}}},
	    "my-gateway": {"name": "My gateway", "wire": "openai-chat-completions",
	      "endpoint": "https://llm.example.test/v1/chat/completions", "key": "MY_GATEWAY_KEY",
	      "models": {"big": {"name": "Big", "window": 200000, "efforts": ["low", "high"],
	        "rates": {"input": 1, "cache_read": 0.1, "cache_write": 1.25, "output": 5}}}}
	  }
	}`)
	s := setupIn(testCatalog(), dir, env{}.get)
	if len(s.problems) != 0 {
		t.Errorf("problems = %q", s.problems)
	}
	offered := s.offered()
	if len(offered) != 2 || offered[0].ID != "anthropic/a1" || offered[0].WindowTokens != 9000 || offered[1].ID != "my-gateway/big" {
		t.Fatalf("offered = %+v, want a1 with the window put over it, then big", offered)
	}
	big := offered[1]
	if big.Name != "Big" || big.Provider != "My gateway" || big.Rates == nil || big.Rates.Output != 5 || !slices.Equal(big.Efforts, []string{"low", "high"}) {
		t.Errorf("big = %+v", big)
	}
	if s.chosen != (choice{Model: "my-gateway/big", Effort: "low"}) {
		t.Errorf("default = %+v", s.chosen)
	}
	found, _ := s.find("anthropic/a1")
	if found.Conn().Endpoint != "https://proxy.test/v1/messages" || found.Window != 9000 || found.Model.Name != "A1" {
		t.Errorf("a1 = %+v at %s", found.Model, found.Conn().Endpoint)
	}
}

// A list of shown models that no connected provider has offers what no list
// does, and is a problem.
func TestAListOfUnconnectedModelsCountsAsNone(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.ModelsFile, `{"show": ["deepseek/deepseek-flash"]}`)
	if s := setupIn(testCatalog(), dir, env{}.get); len(s.problems) != 0 || len(s.offered()) != 0 {
		t.Errorf("with no key: problems %q, offered %v", s.problems, ids(s.offered()))
	}
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	s := setupIn(testCatalog(), dir, env{}.get)
	if got := ids(s.offered()); !slices.Equal(got, []string{"anthropic/a5", "anthropic/a4", "anthropic/a3", "anthropic/a2"}) || s.chosen.Model == "" {
		t.Errorf("offered = %v, default %q; want the newest of the connected provider", got, s.chosen.Model)
	}
	if len(s.problems) != 1 || !strings.Contains(s.problems[0].Why, "show") {
		t.Errorf("problems = %q, want one of the list", s.problems)
	}
}

// A models file that never parsed is a problem, and the keys still work. Nobody
// knows what the person chose, so nothing is chosen for them: no default, no
// model offered, and a Run is refused with the name of the file.
func TestABrokenModelsFileIsAProblem(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "DEEPSEEK_API_KEY=k\n")
	write(t, dir, contract.ModelsFile, `{"default": `)
	a := accountsIn(t, dir)
	now := a.Catalog()
	if len(now.Problems) != 1 || !strings.Contains(now.Problems[0].Path, contract.ModelsFile) {
		t.Errorf("problems = %q, want one naming %s", now.Problems, contract.ModelsFile)
	}
	if !now.KeySet || now.DefaultModel != "" || len(now.Models) != 0 {
		t.Errorf("with a broken models file: connected %v, default %q, offered %v", now.KeySet, now.DefaultModel, ids(now.Models))
	}
	refused := func(err error) bool {
		return models.IsCode(err, models.CodeInvalidArgument) && models.NotRun(err) && strings.Contains(err.Error(), contract.ModelsFile)
	}
	for _, id := range []string{"", "deepseek/deepseek-flash"} {
		if _, _, err := a.Choose(id, ""); !refused(err) {
			t.Errorf("Choose(%q) = %v, want a refusal that names the file", id, err)
		}
	}
	if err := a.SetKey("deepseek", "made-up"); !refused(err) {
		t.Errorf("SetKey = %v, want it refused: the file may name another variable", err)
	}
}

// A models file in the middle of an edit takes nothing away: what it said last
// stays, beside its problem, until it can be read again.
func TestAModelsFileInTheMiddleOfAnEditKeepsWhatItSaid(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\nMY_KEY=k\n")
	good := `{"default": {"model": "mine/m"}, "show": ["mine/m"], "soft_ceiling_tokens": {"mine/m": 9000},
	  "scenarios": {"search": {"effort": "low"}},
	  "providers": {"mine": {"wire": "openai-chat-completions", "endpoint": "https://mine.test", "key": "MY_KEY", "models": {"m": {}}}}}`
	write(t, dir, contract.ModelsFile, good)
	a := accountsIn(t, dir)
	before := a.Catalog()
	for name, broken := range map[string]string{"a comma after the end": good + ",", "a value of another form": `{"providers": "none"}`} {
		write(t, dir, contract.ModelsFile, broken)
		now := a.Catalog()
		if len(now.Problems) != 1 || !strings.Contains(now.Problems[0].Path, contract.ModelsFile) {
			t.Errorf("%s: problems = %q, want one naming %s", name, now.Problems, contract.ModelsFile)
		}
		if now.DefaultModel != "mine/m" || !slices.Equal(ids(now.Models), ids(before.Models)) || a.SoftCeiling("mine/m") != 9000 || a.Scenarios()["search"].Effort != "low" {
			t.Errorf("%s: default %q, offered %v, soft ceiling %d, scenarios %v", name, now.DefaultModel, ids(now.Models), a.SoftCeiling("mine/m"), a.Scenarios())
		}
		if model, _, err := a.Choose("mine/m", ""); model != "mine/m" || err != nil {
			t.Errorf("%s: Choose = %q, %v", name, model, err)
		}
	}
	write(t, dir, contract.ModelsFile, `{}`)
	if now := a.Catalog(); len(now.Problems) != 0 || now.DefaultModel == "mine/m" {
		t.Errorf("once mended: default %q, problems %q; want what the file says now", now.DefaultModel, now.Problems)
	}
}

// A key file that was never read may hold any key, so a model whose provider
// has none known is refused with the file's problem. One whose key is in the
// environment needs no file.
func TestAKeyFileThatIsNotReadIsNotOneWithoutKeys(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, contract.KeyFile), 0o700); err != nil {
		t.Fatal(err)
	}
	a := accountsIn(t, dir)
	a.files.getenv = env{"DEEPSEEK_API_KEY": "k"}.get
	if model, _, err := a.Choose("deepseek/deepseek-flash", ""); model == "" || err != nil {
		t.Errorf("a key of the environment: %q, %v", model, err)
	}
	if _, _, err := a.Choose("anthropic/a1", ""); !models.NotRun(err) || !strings.Contains(err.Error(), filepath.Join(dir, contract.KeyFile)) {
		t.Errorf("a key that is not known: %v, want a refusal that names the file", err)
	}
}

// A key of the models file that names nothing the file states, such as a
// fact misspelled, is a problem that names the key, and the rest of the file
// still counts: read as if it were not there, the fact would be missing with
// nothing to say so.
func TestAKeyTheModelsFileDoesNotStateIsAProblem(t *testing.T) {
	for _, tc := range []struct{ name, key, file string }{
		{"a fact of a model", "thinking_bindings", `{"providers": {"anthropic": {"models": {"a1": {"window": 9000, "thinking_bindings": true}}}}}`},
		{"a fact of a provider", "endpiont", `{"providers": {"anthropic": {"endpiont": "https://proxy.test", "models": {"a1": {"window": 9000}}}}}`},
		{"a choice", "defaults", `{"defaults": {"model": "anthropic/a2"},"providers": {"anthropic": {"models": {"a1": {"window": 9000}}}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
			write(t, dir, contract.ModelsFile, tc.file)
			s := setupIn(testCatalog(), dir, env{}.get)
			if len(s.problems) != 1 || s.problems[0].Path != filepath.Join(dir, contract.ModelsFile) || !strings.Contains(s.problems[0].Why, `"`+tc.key+`"`) {
				t.Errorf("problems = %q, want one that names %s and the key %q", s.problems, contract.ModelsFile, tc.key)
			}
			if found, ok := s.find("anthropic/a1"); !ok || found.Window != 9000 {
				t.Errorf("a1 = %+v %v, want the window the file states beside the key", found.Model, ok)
			}
		})
	}
}

// A model the models file gives a wire of its own that is unknown
// is a problem that names the model, as a provider with such a wire is: a
// Run on it would fail with nothing to say why.
func TestAModelOfTheModelsFileWithAnUnknownWireIsAProblem(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	write(t, dir, contract.ModelsFile, `{"providers": {"anthropic": {"models": {"a1": {"wire": "openai"}, "a2": {"wire": "openai-responses"}}}}}`)
	s := setupIn(testCatalog(), dir, env{}.get)
	if len(s.problems) != 1 || s.problems[0].Path != filepath.Join(dir, contract.ModelsFile) || !strings.Contains(s.problems[0].Why, "anthropic/a1") {
		t.Errorf("problems = %q, want one that names %s and the model anthropic/a1", s.problems, contract.ModelsFile)
	}
}

// An ID with no provider, as a Session made before IDs named providers
// stored it, is the model of the first connected provider that has it.
func TestAnIDWithNoProviderResolves(t *testing.T) {
	c := testCatalog()
	other := c.Providers["anthropic"]
	other.Name, other.Env = "Gateway", []string{"GATEWAY_KEY"}
	c.Providers["a-gateway"] = other
	s := setupIn(c, "", env{"ANTHROPIC_API_KEY": "k"}.get)
	found, ok := s.find("a3")
	if !ok || found.ID != "anthropic/a3" || found.Name != "a3" {
		t.Errorf("a3 = %+v %v, want anthropic/a3 of the provider connected", found.ID, ok)
	}
	if _, ok := s.find("nobody/a3x"); ok {
		t.Error("an unknown ID is found")
	}
}

// With no default named, the default is the cheapest model offered, so a
// person who only wrote a key never pays for the dearest model by accident.
func TestTheDefaultIsTheCheapestModelOffered(t *testing.T) {
	c := catalog.Catalog{Providers: map[string]catalog.Provider{"p": {
		Name: "P", Env: []string{"P_KEY"}, Wire: catalog.WireAnthropicMessages, Endpoint: "https://p.test/v1/messages",
		Models: map[string]catalog.Model{
			"dear":   {Name: "Dear", Released: "2026-03-01", Rates: &catalog.Rates{Input: 8, Output: 40}},
			"cheap":  {Name: "Cheap", Released: "2026-02-01", Rates: &catalog.Rates{Input: 0.1, Output: 0.5}},
			"middle": {Name: "Middle", Released: "2026-01-01", Rates: &catalog.Rates{Input: 2, Output: 10}},
		},
	}}}
	s := setupIn(c, t.TempDir(), env{"P_KEY": "k"}.get)
	if s.chosen.Model != "p/cheap" {
		t.Errorf("default = %+v, want p/cheap", s.chosen)
	}
}

// askedSource is a catalog that records which providers' models are asked
// for.
type askedSource struct {
	c    catalog.Catalog
	kept []string
}

func (s *askedSource) Lean(keep func(string, catalog.Provider) bool) (catalog.Catalog, error) {
	for _, id := range slices.Sorted(maps.Keys(s.c.Providers)) {
		if keep(id, s.c.Providers[id]) {
			s.kept = append(s.kept, id)
		}
	}
	return s.c, nil
}

// Read asks for the models of only the providers connected or added.
func TestReadAsksForTheModelsInUse(t *testing.T) {
	dir := t.TempDir()
	src := &askedSource{c: testCatalog()}
	setupIn(src, dir, env{}.get)
	if len(src.kept) != 0 {
		t.Errorf("with no key and no provider added, the models of %v are asked for", src.kept)
	}
	write(t, dir, contract.ModelsFile, `{"providers": {"deepseek": {}}}`)
	src.kept = nil
	setupIn(src, dir, env{"ANTHROPIC_API_KEY": "k"}.get)
	if !slices.Equal(src.kept, []string{"anthropic", "deepseek"}) {
		t.Errorf("the models of %v are asked for, want anthropic, connected, and deepseek, added", src.kept)
	}
}

// A model lists how long its provider keeps the prompt cache when the
// catalog knows it, and zero when it does not: no default is guessed.
func TestAModelListsItsCacheMinutes(t *testing.T) {
	cat := testCatalog()
	p := cat.Providers["anthropic"]
	a5 := p.Models["a5"]
	a5.CacheMinutes = 60
	p.Models["a5"] = a5
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\nDEEPSEEK_API_KEY=k\n")
	s := setupIn(cat, dir, env{}.get)
	got := map[string]int{}
	for _, m := range s.offered() {
		got[m.ID] = m.CacheMinutes
	}
	if got["anthropic/a5"] != 60 || got["anthropic/a4"] != 0 || got["deepseek/deepseek-flash"] != 0 {
		t.Errorf("cache minutes = %v, want 60 for a5 and 0 for the rest", got)
	}
}

func TestGoogleGeminiProviderConnectsAndCustomGeminiWireLoadsCleanly(t *testing.T) {
	cat := testCatalog()
	cat.Providers["google"] = catalog.Provider{
		Name:     "Google",
		Env:      []string{"GOOGLE_API_KEY", "GEMINI_API_KEY"},
		Wire:     catalog.WireGemini,
		Endpoint: "https://generativelanguage.googleapis.com/v1beta/models",
		Models: map[string]catalog.Model{
			"gemini-2.5-flash-lite": {Name: "Gemini 2.5 Flash-Lite", Window: 1_048_576, Output: 65_536},
		},
	}
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "GEMINI_API_KEY=gem-key\n")
	write(t, dir, contract.ModelsFile, `{"providers": {"custom-gemini": {"name": "Custom Gemini", "wire": "google-gemini", `+
		`"key": "GEMINI_API_KEY", "endpoint": "https://example.invalid/v1beta/models", "models": {"g1": {"window": 100000}}}}}`)
	s := setupIn(cat, dir, env{}.get)
	if len(s.problems) != 0 {
		t.Fatalf("problems = %v, want none", s.problems)
	}
	if _, ok := s.find("google/gemini-2.5-flash-lite"); !ok {
		t.Error("built-in google provider missing from GEMINI_API_KEY connection")
	}
	if _, ok := s.find("custom-gemini/g1"); !ok {
		t.Error("custom google-gemini provider missing")
	}
}
