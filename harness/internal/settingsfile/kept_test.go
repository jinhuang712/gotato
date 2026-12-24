package settingsfile

import (
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A Kept answers a reading that fails with the last good one beside the
// problem. With no good one yet nothing is known, which is a refusal and no
// empty value.
func TestAKeptReadingOutlivesABrokenFile(t *testing.T) {
	t.Parallel()
	var k Kept[int]
	good := func(n int) func() (int, error) { return func() (int, error) { return n, nil } }
	broken := errors.New("/x/a.json does not parse: root value is null")
	bad := func() (int, error) { return 9, broken }

	first := k.Read(bad)
	if first.Value != 0 || !errors.Is(first.Problem, broken) || !errors.Is(first.Unknown, ErrInvalid) || !models.NotRun(first.Unknown) {
		t.Errorf("with no good reading = %+v, want its problem and a refusal", first)
	}
	if text := first.Unknown.Error(); strings.Count(text, ": ") != 1 || !strings.Contains(text, "/x/a.json does not parse, root value is null; fix it first") {
		t.Errorf("refusal = %q, want one part after the code that names the file", text)
	}
	if now := k.Read(good(1)); now != (Reading[int]{Value: 1}) {
		t.Errorf("a good reading = %+v", now)
	}
	if now := k.Read(bad); now.Value != 1 || !errors.Is(now.Problem, broken) || now.Unknown != nil {
		t.Errorf("after a good reading = %+v, want what it found and the problem", now)
	}
	if now := k.Read(good(0)); now != (Reading[int]{}) {
		t.Errorf("a file that states nothing = %+v", now)
	}
}
