package accounts

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

// configDirMode is the mode of the directory the writers make: the person's
// only.
const configDirMode = 0o700

// The keys of the models file the writers change.
const (
	keyDefault      = "default"
	keyShow         = "show"
	keyProviders    = "providers"
	keySoftCeilings = "soft_ceiling_tokens"
	keyScenarios    = "scenarios"
)

// variableName is what a variable of the key file looks like.
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SetKey writes the line variable=value to the key file of dir: it replaces
// the variable's line, or appends one, and keeps every other line as it is.
func SetKey(dir, variable, value string) error {
	value = strings.TrimSpace(value)
	// [SECURITY] a key with a line break would write lines of its own into the key file.
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%w: a key is one line of text", ErrInvalid)
	}
	return editKeys(dir, variable, variable+"="+value)
}

// RemoveKey removes the variable's lines from the key file of dir and keeps
// every other line as it is.
func RemoveKey(dir, variable string) error { return editKeys(dir, variable, "") }

// editKeys puts line in place of the variable's first line, or after the
// last line when it has none, and drops its other lines. An empty line
// drops them all.
func editKeys(dir, variable, line string) error {
	if !variableName.MatchString(variable) {
		return fmt.Errorf("%w: %q is not a variable's name", ErrInvalid, variable)
	}
	return settingsfile.Edit(filepath.Join(dir, contract.KeyFile), func(text []byte) ([]byte, error) {
		return withLine(text, variable, line), nil
	})
}

// withLine is the text of a key file with line in place of those of variable.
func withLine(text []byte, variable, line string) []byte {
	var out []string
	placed := line == ""
	for _, old := range lines(text) {
		name, _, found := strings.Cut(strings.TrimSpace(old), "=")
		if !found || strings.TrimSpace(name) != variable {
			out = append(out, old)
			continue
		}
		if !placed {
			out, placed = append(out, line), true
		}
	}
	if !placed {
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// lines are the lines of a file, with no empty last one.
func lines(raw []byte) []string {
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// ShowModel shows a model in the composer, or stops showing it. With no
// models named in the models file yet, the models offered now are named
// first, so that the others stay as they are.
func (s Setup) ShowModel(dir string, m contract.ShowModel) error {
	found, ok := s.Find(m.Model)
	if !ok {
		return fmt.Errorf("%w: no provider has the model %s", ErrInvalid, m.Model)
	}
	return editSettings(dir, func(doc *settingsfile.Document) error {
		shown, err := shownIn(doc)
		if err != nil {
			return err
		}
		s.show = shown
		return s.setShown(doc, contract.ShowModel{Model: found.ID, Shown: m.Shown})
	})
}

// shownIn is the list of models shown that doc names now, which another change
// may have made since the Setup was read.
func shownIn(doc *settingsfile.Document) (list []string, err error) {
	if raw := doc.Get(keyShow); raw != nil {
		err = json.Unmarshal(raw, &list)
	}
	if err != nil {
		return nil, doesNotParse(keyShow, err)
	}
	return list, nil
}

// setShown shows or hides the model of m's whole ID in the models file.
func (s Setup) setShown(doc *settingsfile.Document, m contract.ShowModel) error {
	list := s.showing(m)
	if len(list) == 0 {
		doc.Delete(keyShow)
		return nil
	}
	return doc.Set(list, keyShow)
}

// showing is the list of models shown once the model of m's whole ID is
// shown or hidden.
func (s Setup) showing(m contract.ShowModel) []string {
	id := m.Model
	list := slices.Clone(s.show)
	if len(list) == 0 {
		for _, m := range s.Offered() {
			list = append(list, m.ID)
		}
	}
	list = slices.DeleteFunc(list, func(entry string) bool {
		found, ok := s.Find(entry)
		return entry == id || ok && found.ID == id
	})
	if m.Shown {
		list = append(list, id)
	}
	return list
}

// SetDefault makes a model the default of a new conversation, with the
// default's effort when the model takes it, and shows it in the composer.
func (s Setup) SetDefault(dir, id string) error {
	found, ok := s.Find(id)
	if !ok {
		return fmt.Errorf("%w: no provider has the model %s", ErrInvalid, id)
	}
	return editSettings(dir, func(doc *settingsfile.Document) error {
		shown, err := shownIn(doc)
		if err != nil {
			return err
		}
		s.show = shown
		if !s.Shows(found.ID) {
			if err := s.setShown(doc, contract.ShowModel{Model: found.ID, Shown: true}); err != nil {
				return err
			}
		}
		return doc.Set(Choice{Model: found.ID, Effort: found.EffortOr(s.Default.Effort)}, keyDefault)
	})
}

// SetSoftCeiling states the soft ceiling of a model in the models file of dir,
// and keeps those of the other models; 0 takes the model's away, and the key
// with the last one.
func (s Setup) SetSoftCeiling(dir string, c contract.SetSoftCeiling) error {
	found, ok := s.Find(c.Model)
	if !ok {
		return fmt.Errorf("%w: no provider has the model %s", ErrInvalid, c.Model)
	}
	return editSettings(dir, func(doc *settingsfile.Document) error {
		if c.Tokens == 0 {
			return dropNamed(doc, keySoftCeilings, found.ID)
		}
		return doc.Set(c.Tokens, keySoftCeilings, found.ID)
	})
}

// SetScenario changes the scenario of a name in the models file of dir to what
// c states, and keeps the others and the keys the person wrote beside those of
// a scenario; one that states nothing is taken away, and the key with the last
// one.
func (s Setup) SetScenario(dir string, c contract.NamedScenario) error {
	stated := c.Scenario
	if err := s.checkScenario(c.Name, &stated); err != nil {
		return err
	}
	return editSettings(dir, func(doc *settingsfile.Document) error {
		if stated == (contract.Scenario{}) {
			return dropNamed(doc, keyScenarios, c.Name)
		}
		return restate(doc, stated, keyScenarios, c.Name)
	})
}

// restate changes the scenario at path to what stated says, key by key.
func restate(doc *settingsfile.Document, stated contract.Scenario, path ...string) error {
	var was contract.Scenario
	if raw := doc.Get(path...); raw != nil {
		if err := json.Unmarshal(raw, &was); err != nil {
			return doesNotParse(strings.Join(path, "."), err)
		}
	}
	before, now := statedKeys(was), statedKeys(stated)
	for key := range before {
		if _, kept := now[key]; !kept {
			doc.Delete(append(path, key)...)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(now)) {
		if now[key] == before[key] {
			continue
		}
		if err := doc.Set(now[key], append(path, key)...); err != nil {
			return err
		}
	}
	return nil
}

// statedKeys are the keys of a scenario in the models file that say something.
func statedKeys(c contract.Scenario) map[string]any {
	keys := map[string]any{}
	raw, _ := json.Marshal(c)
	_ = json.Unmarshal(raw, &keys)
	return keys
}

// checkScenario refuses a scenario no spawn could use, and gives its model the
// whole ID.
func (s Setup) checkScenario(name string, c *contract.Scenario) error {
	if name == "" || strings.ContainsFunc(name, unicode.IsSpace) {
		return fmt.Errorf("%w: a scenario's name is one word", ErrInvalid)
	}
	if c.Context != "" && c.Context != contract.SpawnContextFresh && c.Context != contract.SpawnContextFork {
		return fmt.Errorf("%w: a scenario's context is %s or %s", ErrInvalid, contract.SpawnContextFresh, contract.SpawnContextFork)
	}
	if c.Model == "" {
		return nil
	}
	found, ok := s.Find(c.Model)
	if !ok {
		return fmt.Errorf("%w: no provider has the model %s", ErrInvalid, c.Model)
	}
	if c.Effort != "" && !found.Takes(c.Effort) {
		return fmt.Errorf("%w: the model %s does not take the effort %s", ErrInvalid, found.ID, c.Effort)
	}
	c.Model = found.ID
	return nil
}

// dropNamed takes the value of a name away from those a key of the models file
// holds, and drops the key with the last of them.
func dropNamed(doc *settingsfile.Document, key, name string) error {
	doc.Delete(key, name)
	raw := doc.Get(key)
	if raw == nil {
		return nil
	}
	var left map[string]json.RawMessage
	if err := json.Unmarshal(raw, &left); err != nil {
		return doesNotParse(key, err)
	}
	if len(left) == 0 {
		doc.Delete(key)
	}
	return nil
}

// doesNotParse refuses a change of what a key of the models file holds when
// that is not what it should be.
func doesNotParse(key string, err error) error {
	return fmt.Errorf("%s does not parse: %w", key, err)
}

// AddProvider names a provider in the models file of dir: an empty entry
// adds the catalog's provider of that ID, and a full one a provider of the
// person's own. A provider named already is left as it is.
func AddProvider(dir, id string, e Entry) error {
	return editSettings(dir, func(doc *settingsfile.Document) error {
		if doc.Get(keyProviders, id) != nil {
			return nil
		}
		return doc.Set(e, keyProviders, id)
	})
}

// editSettings lets change change the keys of the models file of dir that it
// means to. The rest stays as the person wrote it.
func editSettings(dir string, change func(doc *settingsfile.Document) error) error {
	path := filepath.Join(dir, contract.ModelsFile)
	return settingsfile.Edit(path, func(text []byte) ([]byte, error) {
		// [DATA-LOSS] a file that does not parse is never written over, so the person's text is kept.
		doc, err := settingsfile.Parse(text)
		if err != nil {
			return nil, fmt.Errorf("%w: %s does not parse: %w", ErrInvalid, path, err)
		}
		if err := change(doc); err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrInvalid, contract.ModelsFile, err)
		}
		return doc.Text(), nil
	})
}

// writeWhole writes data to a temporary file beside path and renames it
// over path, so the file is whole or as it was.
func writeWhole(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, configDirMode); err != nil {
		return fmt.Errorf("provider: make %s: %w", dir, err)
	}
	// [DATA-LOSS] a half-written file never stays beside the person's own.
	if err := fsname.WriteFileAtomic(path, data, mode); err != nil {
		return fmt.Errorf("provider: write %s: %w", path, err)
	}
	return nil
}
