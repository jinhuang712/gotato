package accounts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models/catalog"
)

// files are the person's files in the configuration directory, and the
// environment, which counts before the key file.
type files struct {
	// dir is the directory. Empty has no file, and refuses every change.
	dir    string
	getenv func(string) string
}

// filesIn are the files of dir; a nil getenv is os.Getenv.
func filesIn(dir string, getenv func(string) string) files {
	if getenv == nil {
		getenv = os.Getenv
	}
	return files{dir: dir, getenv: getenv}
}

// keys is the key file.
func (f files) keys() settingsfile.File { return settingsfile.In(f.dir, contract.KeyFile) }

// models is the models file.
func (f files) models() settingsfile.File { return settingsfile.In(f.dir, contract.ModelsFile) }

// stated is what the files say at one moment.
type stated struct {
	settings settings
	keys     keys
	// signIn is the sign-in with ChatGPT, nil with no directory to keep one in.
	signIn *signInRecord
	// problems are what could not be read of the files.
	problems []string
}

// read reads every file. One that cannot be read is a problem, and the rest
// still counts.
func (f files) read() stated {
	doc, err := f.models().Read()
	if err != nil {
		return f.with(settings{}, err)
	}
	s, err := settingsOf(doc)
	if err == nil {
		err = unreadKey(doc)
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", f.models().Path(), err)
	}
	return f.with(s, err)
}

// with is what the files say when the models file states s; unread is what
// could not be read of it.
func (f files) with(s settings, unread error) stated {
	out := stated{settings: s, keys: keys{getenv: f.getenv}}
	var keysErr, signInErr error
	out.keys.file, keysErr = f.readKeys()
	if f.dir != "" {
		var signIn signInRecord
		signIn, signInErr = signInFileIn(f.dir).read()
		out.signIn = &signIn
	}
	for _, err := range []error{keysErr, unread, signInErr} {
		if err != nil {
			out.problems = append(out.problems, err.Error())
		}
	}
	return out
}

// readKeys are the values of the variables the key file names.
func (f files) readKeys() (map[string]string, error) {
	text, err := f.keys().Text()
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for line := range strings.SplitSeq(string(text), "\n") {
		if variable, value, ok := keyLine(line); ok {
			values[variable] = value
		}
	}
	return values, nil
}

// keyLine reads a line of the key file. ok is false for one that sets no
// variable, such as a comment.
func keyLine(line string) (variable, value string, ok bool) {
	variable, value, ok = strings.Cut(line, "=")
	return strings.TrimSpace(variable), strings.TrimSpace(value), ok
}

// keys are the values of variables, as the environment and the key file set
// them.
type keys struct {
	getenv func(string) string
	file   map[string]string
}

// of is the first value that is set of variables, or "".
func (k keys) of(variables ...string) string {
	for _, name := range variables {
		if value := cmp.Or(k.getenv(name), k.file[name]); value != "" {
			return value
		}
	}
	return ""
}

// variableName is what a variable of the key file looks like.
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// checkVariable refuses a variable the key file cannot hold, wherever it is
// named: a key could never be written for it.
func checkVariable(name string) error {
	if !variableName.MatchString(name) {
		return invalid("%q is not a variable's name", name)
	}
	return nil
}

// settings is what the person states in the models file.
type settings struct {
	// Default is the model and effort a new conversation uses.
	Default choice `json:"default"`
	// Show are the models the selector offers, as "<provider>/<model>".
	// None offers the newest models of each connected provider.
	Show []string `json:"show,omitempty"`
	// Providers add a provider the catalog lacks, or put facts over one it
	// has, by provider ID.
	Providers map[string]entry `json:"providers,omitempty"`
	// SoftCeilingTokens are the sizes past which a conversation compacts when
	// a Run ends, by "<provider>/<model>". A model it does not name keeps the
	// runtime's, and a negative size turns it off.
	SoftCeilingTokens map[string]int `json:"soft_ceiling_tokens,omitempty"`
	// Scenarios are what a Session spawned for a kind of work uses, by the
	// name of the kind.
	Scenarios map[string]contract.Scenario `json:"scenarios,omitempty"`
}

// choice is a model and an effort.
type choice struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// entry is a provider as the person states it: the catalog's facts, and Key,
// the variable that holds its key.
type entry struct {
	catalog.Provider

	Key string `json:"key,omitempty"`
}

// settingsOf reads the models file. What it does not state is left zero.
func settingsOf(doc *settingsfile.Document) (settings, error) {
	var s settings
	if _, err := doc.Decode(&s); err != nil {
		return settings{}, err
	}
	return s, nil
}

// unreadKey names a key of the models file that settings does not have.
//
// [DATA-LOSS] a key the file misspells, such as a fact of a model, would be left out with nothing to say so.
func unreadKey(doc *settingsfile.Document) error {
	strict := json.NewDecoder(bytes.NewReader(doc.Text()))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&settings{}); err != nil {
		return fmt.Errorf("%w; the key is not read", err)
	}
	return nil
}
