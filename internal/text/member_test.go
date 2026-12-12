package text

import "testing"

// A member is taken out of a JSON object, the rest keeps its text as it was
// written, and anything else comes back as it is.
func TestSplitMember(t *testing.T) {
	member, rest, found := SplitMember([]byte(`{"a":"<b>","k":"v"}`), "k")
	if !found || string(member) != `"v"` || string(rest) != `{"a":"<b>"}` {
		t.Fatalf("split = %s, %s, %v", member, rest, found)
	}
	for _, object := range []string{`{"a":1}`, `[1,"k"]`, `{"a":"k"}`, `not json "k"`} {
		if member, rest, found := SplitMember([]byte(object), "k"); found || member != nil || string(rest) != object {
			t.Errorf("%s: split = %s, %s, %v, want it as it is", object, member, rest, found)
		}
	}
}
