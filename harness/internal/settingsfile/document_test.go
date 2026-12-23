package settingsfile

import (
	"testing"
)

// change is one change of a document.
type change func(d *Document) error

func set(value any, path ...string) change {
	return func(d *Document) error { return d.Set(value, path...) }
}

func remove(path ...string) change {
	return func(d *Document) error { d.Delete(path...); return nil }
}

// A change touches the member it names and leaves every other byte: the order
// of the keys, the spacing, the escapes and the keys nobody reads.
func TestAChangeLeavesTheRestAsWritten(t *testing.T) {
	t.Parallel()
	const file = "{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {\n\t\t\"x\": [1,2]\n\t},\n\t\"b\": null\n}"
	for name, c := range map[string]struct {
		text   string
		change change
		want   string
	}{
		"a value": {file, set(true, "a", "x"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {\n\t\t\"x\": true\n\t},\n\t\"b\": null\n}"},
		"a new member of an object on many lines": {file, set([]string{"&"}, "a", "y"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {\n\t\t\"x\": [1,2],\n\t\t\"y\": [\n\t\t\t\"&\"\n\t\t]\n\t},\n\t\"b\": null\n}"},
		"a new member of an object on one line": {file, set(map[string]int{"m": 1}, "z", "o"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0, \"o\": {\"m\":1}},\n\n\t\"a\" : {\n\t\t\"x\": [1,2]\n\t},\n\t\"b\": null\n}"},
		"a member of a null": {file, set(1, "b", "c"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {\n\t\t\"x\": [1,2]\n\t},\n\t\"b\": {\n\t\t\"c\": 1\n\t}\n}"},
		"the first member away": {file, remove("z"),
			"{\n\t\"a\" : {\n\t\t\"x\": [1,2]\n\t},\n\t\"b\": null\n}"},
		"the last member away": {file, remove("b"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {\n\t\t\"x\": [1,2]\n\t}\n}"},
		"the only member away": {file, remove("a", "x"),
			"{\n\t\"z\": {\"url\": \"http://h/?a=1&b=2\", \"n\":1.0},\n\n\t\"a\" : {},\n\t\"b\": null\n}"},
		"a member that is not there": {file, remove("z", "gone", "x"), file},
		"a file with no text":        {"", set("v", "a", "b"), "{\n  \"a\": {\n    \"b\": \"v\"\n  }\n}\n"},
		"a file on one line":         {`{"a":{"b":1}}`, set(2, "a", "c"), `{"a":{"b":1, "c": 2}}`},
		"a key there twice":          {`{"a":1,"b":2,"a":3}`, remove("a"), `{"b":2}`},
		"the last of two":            {`{"a":1,"a":2}`, set(3, "a"), `{"a":1,"a":3}`},
		"a key with an escape":       {`{"\u0061":1}`, set(2, "a"), `{"\u0061":2}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, err := parse([]byte(c.text))
			if err != nil {
				t.Fatal(err)
			}
			if err := c.change(d); err != nil {
				t.Fatal(err)
			}
			if got := string(d.Text()); got != c.want {
				t.Errorf("text:\n%s\nwant:\n%s", got, c.want)
			}
			if _, err := parse(d.Text()); err != nil {
				t.Errorf("the text no longer parses: %v", err)
			}
		})
	}
}

func TestGetReadsAsAReaderOfTheFileDoes(t *testing.T) {
	t.Parallel()
	d, err := parse([]byte(`{"a": {"b": [1, 2]}, "a": {"b": "last"}, "n": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(d.Get("a", "b")); got != `"last"` {
		t.Errorf("a.b = %s, want the last one", got)
	}
	for _, path := range [][]string{{"x"}, {"n", "b"}, {"a", "x"}} {
		if got := d.Get(path...); got != nil {
			t.Errorf("%v = %s, want nothing", path, got)
		}
	}
}

// What is no object is never written over, and neither is a file that does not
// parse.
func TestWhatIsNoObjectIsRefused(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"null", "[1]", `{"a": `, "{} {}"} {
		if _, err := parse([]byte(text)); err == nil {
			t.Errorf("parse(%q) took it", text)
		}
	}
	d, err := parse([]byte(`{"a": [1]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Set(1, "a", "b"); err == nil || err.Error() != "a is not an object" {
		t.Errorf("Set inside a list = %v", err)
	}
	if got := string(d.Text()); got != `{"a": [1]}` {
		t.Errorf("a refused change left %s", got)
	}
}
