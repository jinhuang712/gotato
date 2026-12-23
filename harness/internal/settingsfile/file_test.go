package settingsfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// written is the File of name in a directory of its own, holding text.
func written(t *testing.T, text string) File {
	t.Helper()
	f := In(t.TempDir(), "file.json")
	if err := os.WriteFile(f.Path(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// setA is a change that sets one member.
func setA(d *Document) error { return d.Set(1, "a", "b") }

// A file that is not there reads as empty, and so does that of a person with
// no directory, whose changes are refused.
func TestAMissingFileReadsAsEmpty(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]File{"no file": In(t.TempDir(), "file.json"), "no directory": In("", "file.json")} {
		if doc, err := f.Read(); err != nil || doc.Get("a") != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := In("", "file.json").Change(setA); !errors.Is(err, ErrNoDir) || !models.IsCode(err, models.CodeInvalidArgument) {
		t.Errorf("a change with no directory = %v", err)
	}
}

// A text the person has to put right is ErrInvalid, names the file and is
// never written over.
func TestAWrongTextIsThePersonsToPutRight(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"half a text": `{"a": `, "null": "null", "a list where an object is due": `{"a": [1]}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := written(t, text)
			err := f.Change(setA)
			if !errors.Is(err, ErrInvalid) || !models.IsCode(err, models.CodeInvalidArgument) || !strings.Contains(err.Error(), f.Path()) {
				t.Errorf("Change = %v", err)
			}
			if raw, _ := os.ReadFile(f.Path()); string(raw) != text {
				t.Errorf("the file became %q", raw)
			}
		})
	}
	f := written(t, "null")
	if _, err := f.Read(); err == nil || err.Error() != f.Path()+" does not parse: root value is null" {
		t.Errorf("Read = %v", err)
	}
}

// A file that cannot be read or written is no mistake of the person's change,
// so its error has no code.
func TestAFailureOfTheDiskHasNoCode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "file.json", "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	f := In(dir, "file.json")
	_, readErr := f.Read()
	for name, err := range map[string]error{"Read": readErr, "Change": f.Change(setA)} {
		if _, coded := errors.AsType[*models.RuntimeError](err); err == nil || coded {
			t.Errorf("%s = %v, want an error with no code", name, err)
		}
	}
}

// Decode reads a value where there is one, and says where one of another form
// stands.
func TestDecodeReadsAValue(t *testing.T) {
	t.Parallel()
	d, err := parse([]byte(`{"a": {"b": 2}}`))
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if found, err := d.Decode(&n, "a", "b"); !found || err != nil || n != 2 {
		t.Errorf("a.b = %d, %v, %v", n, found, err)
	}
	if found, err := d.Decode(&n, "a", "c"); found || err != nil {
		t.Errorf("a.c = %v, %v", found, err)
	}
	if _, err := d.Decode(&n, "a"); err == nil || !strings.HasPrefix(err.Error(), "a does not parse: ") {
		t.Errorf("a as a number = %v", err)
	}
}
