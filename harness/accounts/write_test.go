package accounts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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
	write(t, dir, contract.KeyFile, "# my keys\nOTHER=1\nDEEPSEEK_API_KEY=old\n\nexport PATH=x\n")
	if err := SetKey(dir, "DEEPSEEK_API_KEY", " made-up-1 "); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, contract.KeyFile), "# my keys\nOTHER=1\nDEEPSEEK_API_KEY=made-up-1\n\nexport PATH=x\n"; got != want {
		t.Errorf("key file = %q, want %q", got, want)
	}
	if err := SetKey(dir, "ANTHROPIC_API_KEY", "made-up-2"); err != nil {
		t.Fatal(err)
	}
	if got := connected(Read(testCatalog(), dir, env{}.get)); !slices.Equal(got, []string{"anthropic", "deepseek"}) {
		t.Errorf("connected = %v, want both", got)
	}
	info, err := os.Stat(filepath.Join(dir, contract.KeyFile))
	if err != nil || info.Mode().Perm() != keyFileMode {
		t.Errorf("key file mode = %v %v, want %v", info.Mode().Perm(), err, os.FileMode(keyFileMode))
	}
	if err := RemoveKey(dir, "DEEPSEEK_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, dir, contract.KeyFile), "# my keys\nOTHER=1\n\nexport PATH=x\nANTHROPIC_API_KEY=made-up-2\n"; got != want {
		t.Errorf("after the removal the key file = %q, want %q", got, want)
	}
	if got := connected(Read(testCatalog(), dir, env{}.get)); !slices.Equal(got, []string{"anthropic"}) {
		t.Errorf("connected = %v, want anthropic", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the directory holds %d files, want only the key file", len(entries))
	}
}

// A key file made by the writer lives in a directory only the person can
// read, and a key of two lines or a variable that is not a name is
// refused.
func TestSetKeyMakesAPrivateFileAndRefusesBadInput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gotato")
	if err := SetKey(dir, "A_KEY", "made-up"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != configDirMode {
		t.Errorf("directory mode = %v %v", info.Mode().Perm(), err)
	}
	for _, bad := range [][2]string{{"A_KEY", "one\nB=two"}, {"A_KEY", "  "}, {"A KEY", "x"}, {"", "x"}} {
		if err := SetKey(dir, bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("SetKey(%q, %q) = %v, want ErrInvalid", bad[0], bad[1], err)
		}
	}
	if got := read(t, dir, contract.KeyFile); got != "A_KEY=made-up\n" {
		t.Errorf("key file = %q", got)
	}
}

// Showing, hiding and choosing the default change only those keys of the
// models file: the person's own providers and keys the window does not
// know stay.
func TestChoicesKeepThePersonsProviders(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.KeyFile, "ANTHROPIC_API_KEY=k\n")
	write(t, dir, contract.ModelsFile, `{"theme_note": "mine", "providers": {"gw": {"wire": "openai-chat-completions",
	  "endpoint": "https://gw.test/v1", "key": "GW_KEY", "extra": true, "models": {"m": {}}}}}`)
	setup := func() Setup { return Read(testCatalog(), dir, env{}.get) }
	if err := setup().ShowModel(dir, contract.ShowModel{Model: "anthropic/a5", Shown: false}); err != nil {
		t.Fatal(err)
	}
	if got := ids(setup().Offered()); !slices.Equal(got, []string{"anthropic/a4", "anthropic/a3", "anthropic/a2"}) {
		t.Errorf("offered after hiding a5 = %v", got)
	}
	if err := setup().SetDefault(dir, "anthropic/a1"); err != nil {
		t.Fatal(err)
	}
	s := setup()
	if s.Default.Model != "anthropic/a1" || s.Default.Effort != "high" || !s.Shows("anthropic/a1") {
		t.Errorf("default = %+v, shown %v", s.Default, s.Shows("anthropic/a1"))
	}
	var doc map[string]map[string]any
	_ = json.Unmarshal([]byte(read(t, dir, contract.ModelsFile)), &struct{ Providers *map[string]map[string]any }{&doc})
	if doc["gw"]["extra"] != true || doc["gw"]["key"] != "GW_KEY" {
		t.Errorf("the person's provider became %v", doc["gw"])
	}
	var top map[string]any
	_ = json.Unmarshal([]byte(read(t, dir, contract.ModelsFile)), &top)
	if top["theme_note"] != "mine" {
		t.Errorf("an unknown key was lost: %v", top)
	}
	if err := setup().ShowModel(dir, contract.ShowModel{Model: "nobody/none", Shown: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("showing an unknown model = %v, want ErrInvalid", err)
	}
}

// A models file that does not parse is never written over.
func TestABrokenModelsFileIsKept(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, contract.ModelsFile, `{"default": `)
	if err := AddProvider(dir, "deepseek", Entry{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("AddProvider on a broken file = %v, want ErrInvalid", err)
	}
	if got := read(t, dir, contract.ModelsFile); got != `{"default": ` {
		t.Errorf("the broken file became %q", got)
	}
}

// Adding a catalog's provider names it, as added, and a provider of one's
// own joins the providers with its models.
func TestAddProvider(t *testing.T) {
	dir := t.TempDir()
	if err := AddProvider(dir, "deepseek", Entry{}); err != nil {
		t.Fatal(err)
	}
	own := Entry{Key: "OWN_KEY"}
	own.Name, own.Wire, own.Endpoint = "Own", "openai-chat-completions", "https://own.test/v1/chat/completions"
	if err := AddProvider(dir, "own", own); err != nil {
		t.Fatal(err)
	}
	s := Read(testCatalog(), dir, env{"OWN_KEY": "k"}.get)
	added := map[string]bool{}
	for _, p := range s.Providers() {
		added[p.ID] = p.Added
	}
	if !added["deepseek"] || added["anthropic"] || !added["own"] {
		t.Errorf("added = %v", added)
	}
	if a, ok := s.Account("own"); !ok || !a.Connected() || a.KeyVariable() != "OWN_KEY" {
		t.Errorf("own = %+v %v", a.Info(), ok)
	}
}

// ids are the IDs of models.
func ids(models []contract.ModelInfo) []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.ID
	}
	return out
}

// A write leaves the file whole with its mode, whatever the old one's was, or
// names the file and leaves no temporary file beside it.
func TestWriteWholeReplacesTheFileOrLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.json")
	if err := os.WriteFile(path, []byte("a longer old text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(path, []byte("new"), keyFileMode); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file = %q, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", info.Mode().Perm())
	}

	// A directory that holds something is never renamed over.
	taken := filepath.Join(dir, "taken")
	if err := os.MkdirAll(filepath.Join(taken, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(taken, []byte("new"), keyFileMode); err == nil || !strings.HasPrefix(err.Error(), "provider: write "+taken+": ") {
		t.Errorf("writeWhole over a directory = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("the directory holds %v, want the file and the directory alone", entries)
	}

	// A parent that is a file cannot be made a directory.
	parent := filepath.Join(path, "sub")
	if err := writeWhole(filepath.Join(parent, "x"), nil, keyFileMode); err == nil || !strings.HasPrefix(err.Error(), "provider: make "+parent+": ") {
		t.Errorf("writeWhole under a file = %v", err)
	}
}
