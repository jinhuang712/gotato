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
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
	"github.com/jinhuang712/gotato/models/catalog"
)

// files are the person's files in the configuration directory, and the
// environment, which counts before the key file. Of a file that cannot be read,
// such as one in the middle of an edit, what it said last stays.
type files struct {
	// dir is the directory. Empty has no file, and refuses every change.
	dir    string
	getenv func(string) string

	// lastModels and lastKeys are the readings of the files.
	lastModels settingsfile.Kept[modelsReading]
	lastKeys   settingsfile.Kept[map[string]string]
	// signIn is the file of the sign-in with ChatGPT, which keeps its own
	// reading: a Run goes by the same one as the catalog.
	signIn *signInFile
}

// filesIn are the files of dir; a nil getenv is os.Getenv.
func filesIn(dir string, getenv func(string) string) *files {
	if getenv == nil {
		getenv = os.Getenv
	}
	return &files{dir: dir, getenv: getenv, signIn: signInFileIn(dir)}
}

// keys is the key file.
func (f *files) keys() settingsfile.File { return settingsfile.In(f.dir, contract.KeyFile) }

// models is the models file.
func (f *files) models() settingsfile.File { return settingsfile.In(f.dir, contract.ModelsFile) }

// stated is what the files say at one moment.
type stated struct {
	settings settings
	keys     keys
	// signIn is the sign-in with ChatGPT, nil with no directory to keep one in.
	signIn *signInRecord
	// unknown is why nothing is known of the settings, and unknownKeys why a
	// key or a sign-in may be there that is not known. Each refuses what needs
	// it, and is nil once its files were read.
	unknown, unknownKeys error
	// problems are what could not be read of the files, and modelsFile is the
	// path of the models file, for what is wrong in it.
	problems   []contract.Problem
	modelsFile string
}

// modelsReading is a reading of the models file.
type modelsReading struct {
	settings settings
	// unread names what the file states and settings does not have, nil for
	// nothing. The rest still counts.
	unread error
}

// read reads every file. One that cannot be read is a problem, and the rest
// still counts.
func (f *files) read() stated {
	now := f.lastModels.Read(f.readModels)
	out := f.with(now.Value.settings, cmp.Or(now.Problem, now.Value.unread))
	out.unknown = now.Unknown
	return out
}

// readModels reads the models file.
func (f *files) readModels() (modelsReading, error) {
	doc, err := f.models().Read()
	if err != nil {
		return modelsReading{}, err
	}
	path := f.models().Path()
	named := func(err error) error { return fmt.Errorf("%s: %w", path, problem.FileError{Path: path, Err: err}) }
	s, err := settingsOf(doc)
	if err != nil {
		return modelsReading{}, named(err)
	}
	out := modelsReading{settings: s}
	if err := unreadKey(doc); err != nil {
		out.unread = named(err)
	}
	return out, nil
}

// with is what the files say when the models file states s; wrong is what is
// wrong with that file.
func (f *files) with(s settings, wrong error) stated {
	keyFile := f.lastKeys.Read(f.readKeys)
	out := stated{settings: s, keys: keys{getenv: f.getenv, file: keyFile.Value}, unknownKeys: keyFile.Unknown, modelsFile: f.models().Path()}
	var signInProblem error
	if f.dir != "" {
		signIn := f.signIn.known()
		out.signIn, signInProblem = &signIn.Value, signIn.Problem
		out.unknownKeys = cmp.Or(out.unknownKeys, signIn.Unknown)
	}
	for _, read := range []struct {
		path string
		err  error
	}{{f.keys().Path(), keyFile.Problem}, {f.models().Path(), wrong}, {f.signIn.file.Path(), signInProblem}} {
		if read.err != nil {
			out.problems = append(out.problems, problem.Of(read.path, read.err))
		}
	}
	return out
}

// key is the value of a variable, in the environment or else in the key file.
func (f *files) key(variable string) string {
	return keys{getenv: f.getenv, file: f.lastKeys.Read(f.readKeys).Value}.of(variable)
}

// readKeys are the values of the variables the key file names.
func (f *files) readKeys() (map[string]string, error) {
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
// variable, such as a comment. An optional leading "export " and matched
// surrounding single or double quotes around the value are stripped.
func keyLine(line string) (variable, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	if rest, had := strings.CutPrefix(trimmed, "export"); had && len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
		trimmed = strings.TrimSpace(rest)
	}
	variable, value, ok = strings.Cut(trimmed, "=")
	if !ok {
		return "", "", false
	}
	variable = strings.TrimSpace(variable)
	if variable == "" {
		return "", "", false
	}
	value = unwrapQuoted(strings.TrimSpace(value))
	return variable, value, true
}

func unwrapQuoted(v string) string {
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	return v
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
