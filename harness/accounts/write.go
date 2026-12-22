package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The modes of the files and the directory the writers make: the person's
// only.
const (
	keyFileMode    = 0o600
	modelsFileMode = 0o600
	configDirMode  = 0o700
)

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

// writing keeps one change of the person's files at a time.
//
// [CONCURRENCY] each writer reads a file, changes it and writes it whole; two at once would lose one change.
var writing sync.Mutex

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
	writing.Lock()
	defer writing.Unlock()
	path := filepath.Join(dir, contract.KeyFile)
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("provider: read %s: %w", path, err)
	}
	var out []string
	placed := line == ""
	for _, old := range lines(raw) {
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
	text := strings.Join(out, "\n")
	if text != "" {
		text += "\n"
	}
	return writeWhole(path, []byte(text), keyFileMode)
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
	return editSettings(dir, func(doc map[string]json.RawMessage) error {
		return putJSON(doc, keyShow, s.showing(contract.ShowModel{Model: found.ID, Shown: m.Shown}))
	})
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
	return editSettings(dir, func(doc map[string]json.RawMessage) error {
		if !s.Shows(found.ID) {
			if err := putJSON(doc, keyShow, s.showing(contract.ShowModel{Model: found.ID, Shown: true})); err != nil {
				return err
			}
		}
		return putJSON(doc, keyDefault, Choice{Model: found.ID, Effort: found.EffortOr(s.Default.Effort)})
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
	return editNamed(dir, keySoftCeilings, func(stated map[string]int) {
		stated[found.ID] = c.Tokens
		if c.Tokens == 0 {
			delete(stated, found.ID)
		}
	})
}

// SetScenario puts a scenario in place of the one of its name in the models
// file of dir, and keeps the others; one that states nothing is taken away,
// and the key with the last one.
func (s Setup) SetScenario(dir string, c contract.NamedScenario) error {
	stated := c.Scenario
	if err := s.checkScenario(c.Name, &stated); err != nil {
		return err
	}
	return editNamed(dir, keyScenarios, func(all map[string]any) {
		all[c.Name] = stated
		if stated == (contract.Scenario{}) {
			delete(all, c.Name)
		}
	})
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

// editNamed changes the values a key of the models file of dir holds by name,
// and drops the key with the last of them.
func editNamed[V any](dir, key string, change func(named map[string]V)) error {
	return editSettings(dir, func(doc map[string]json.RawMessage) error {
		named := map[string]V{}
		if raw, ok := doc[key]; ok {
			if err := json.Unmarshal(raw, &named); err != nil {
				return fmt.Errorf("%w: %s of %s does not parse: %v", ErrInvalid, key, contract.ModelsFile, err)
			}
		}
		change(named)
		if len(named) == 0 {
			delete(doc, key)
			return nil
		}
		return putJSON(doc, key, named)
	})
}

// AddProvider names a provider in the models file of dir: an empty entry
// adds the catalog's provider of that ID, and a full one a provider of the
// person's own. A provider named already is left as it is.
func AddProvider(dir, id string, e Entry) error {
	return editSettings(dir, func(doc map[string]json.RawMessage) error {
		providers := map[string]json.RawMessage{}
		if raw, ok := doc[keyProviders]; ok {
			if err := json.Unmarshal(raw, &providers); err != nil {
				return fmt.Errorf("provider: read the providers of %s: %w", contract.ModelsFile, err)
			}
		}
		if _, ok := providers[id]; ok {
			return nil
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("provider: encode the provider %s: %w", id, err)
		}
		providers[id] = raw
		return putJSON(doc, keyProviders, providers)
	})
}

// putJSON sets a key of the models file to value, and removes it when value
// is an empty list.
func putJSON(doc map[string]json.RawMessage, key string, value any) error {
	if list, ok := value.([]string); ok && len(list) == 0 {
		delete(doc, key)
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("provider: encode %s: %w", key, err)
	}
	doc[key] = raw
	return nil
}

// editSettings reads the models file of dir, lets change change the keys it
// means to, and writes it whole, indented. The keys it does not change stay
// as the person wrote them.
func editSettings(dir string, change func(doc map[string]json.RawMessage) error) error {
	writing.Lock()
	defer writing.Unlock()
	path := filepath.Join(dir, contract.ModelsFile)
	doc := map[string]json.RawMessage{}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("provider: read %s: %w", path, err)
	case len(bytes.TrimSpace(raw)) > 0:
		// [DATA-LOSS] a file that does not parse is never written over, so the person's text is kept.
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%w: %s does not parse: %v", ErrInvalid, path, err)
		}
	}
	if err := change(doc); err != nil {
		return err
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("provider: encode %s: %w", path, err)
	}
	return writeWhole(path, append(out, '\n'), modelsFileMode)
}

// writeWhole writes data to a temporary file beside path and renames it
// over path, so the file is whole or as it was.
func writeWhole(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, configDirMode); err != nil {
		return fmt.Errorf("provider: make %s: %w", dir, err)
	}
	temp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("provider: write %s: %w", path, err)
	}
	_, err = temp.Write(data)
	err = errors.Join(err, temp.Chmod(mode), temp.Close())
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		// [DATA-LOSS] a half-written file never stays beside the person's own.
		_ = os.Remove(temp.Name())
		return fmt.Errorf("provider: write %s: %w", path, err)
	}
	return nil
}
