package record

import "testing"

// A damaged log is refused, and not a panic: a clone copies Entries that a
// store read back.
func TestCloneRefusesAnEntryThatIsNoObject(t *testing.T) {
	t.Parallel()
	for _, data := range []string{`null`, `[]`, `"x"`, `{`} {
		if out, err := dataIn([]byte(data), "copy"); err == nil {
			t.Errorf("dataIn(%s) = %s, want an error", data, out)
		}
	}
}
