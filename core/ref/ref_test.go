package ref_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core/ref"
)

func TestRefForm(t *testing.T) {
	if got := ref.Result("c1").String(); got != "result:c1" {
		t.Errorf("Result = %q", got)
	}
	if got := ref.Message("m1").String(); got != "msg:m1" {
		t.Errorf("Message = %q", got)
	}
	if got := ref.Calls(3, 2).String(); got != "calls:3.2" {
		t.Errorf("Calls = %q", got)
	}
	if segment, group, ok := ref.Calls(3, 2).Group(); segment != 3 || group != 2 || !ok {
		t.Errorf("Group = %d, %d, %v", segment, group, ok)
	}
	if _, _, ok := ref.Message("3.2").Group(); ok {
		t.Error("a Message has a group")
	}
	if got := (ref.Ref{}).String(); got != "" {
		t.Errorf("zero Ref = %q", got)
	}
	if ref.ReadResult != "read_result" || ref.ReadSegment != "read_segment" {
		t.Errorf("tool IDs changed: %q, %q: Segments already written name them", ref.ReadResult, ref.ReadSegment)
	}
}

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in   string
		want ref.Ref
	}{
		{"result:c1", ref.Result("c1")},
		{"  result:c2 ", ref.Result("c2")},
		{"msg:m1", ref.Message("m1")},
		{"\tmsg:m-2\n", ref.Message("m-2")},
		{"calls:3.2", ref.Calls(3, 2)},
	} {
		in, want := c.in, c.want
		got, ok := ref.Parse(in)
		if !ok || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, ok, want)
		}
		if again, ok := ref.Parse(got.String()); !ok || again != got {
			t.Errorf("Parse(String(%v)) = %v, %v", got, again, ok)
		}
	}
	for _, in := range []string{"", "result:", "msg:", "c1", "Result:c1", "ref msg:m1", "calls:", "calls:3", "calls:a.b"} {
		if got, ok := ref.Parse(in); ok {
			t.Errorf("Parse(%q) = %v, want no ref", in, got)
		}
	}
}

func TestSafe(t *testing.T) {
	for _, id := range []string{"c1", "call_9a2", "toolu_01-x.y"} {
		if !ref.Safe(id) {
			t.Errorf("Safe(%q) = false", id)
		}
	}
	for _, id := range []string{"", "a b", "a\nb", "a]b", "a[b", `a"b`, "a<b", "a>b", `a\b`, "a\x7fb", "a\u00a0b", "a\u0085b", "a\u2028b"} {
		if ref.Safe(id) {
			t.Errorf("Safe(%q) = true", id)
		}
	}
}
