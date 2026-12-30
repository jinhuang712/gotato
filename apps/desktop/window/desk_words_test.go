package window

import (
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The words that changed within a line are marked, and none where the two lines have too
// little in common.
func TestChangedWords(t *testing.T) {
	for _, c := range []struct{ name, before, after, removed, added string }{
		{"a name", "\tw.WriteHeader(http.StatusOK)", "\tw.WriteHeader(http.StatusCreated)", "StatusOK", "StatusCreated"},
		{"code around it", "\tjson.NewDecoder(r.Body).Decode(&order)", "\tif err := json.NewDecoder(r.Body).Decode(&order); err != nil {", "", "if err :=|; err != nil {"},
		{"a number", "const Port = 8080", "const Port = 8090", "8080", "8090"},
		{"places a sign apart are one", "call(a.b, rest, more, of, it)", "call(c.d, rest, more, of, it)", "a.b", "c.d"},
		{"the indent", "\treturn value", "\t\treturn value", "", "\t"},
		{"letters of any script", "// 订单已保存 today", "// 订单已取消 today", "订单已保存", "订单已取消"},
		{"the ending", "a  [CRLF]", "a  [LF]", "CRLF", "LF"},
		{"another line", "save(order)", "return http.StatusBadRequest", "", ""},
		{"no line", "", "a", "", ""},
		{"as long as a file", strings.Repeat("a ", wordsMost), strings.Repeat("a ", wordsMost) + "b", "", ""},
	} {
		if got := wordsAt(c.before, changedWords(c.before, c.after)); got != c.removed {
			t.Errorf("%s: %q is marked as removed, want %q", c.name, got, c.removed)
		}
		if got := wordsAt(c.after, changedWords(c.after, c.before)); got != c.added {
			t.Errorf("%s: %q is marked as added, want %q", c.name, got, c.added)
		}
	}
}

// wordsAt are the places of a line, with a bar between two of them.
func wordsAt(line string, places []textPlace) string {
	var out []string
	for _, p := range places {
		out = append(out, string([]rune(line)[p.from:p.to]))
	}
	return strings.Join(out, "|")
}

// A ground cuts the runs of a line where it starts and ends, and leaves its text whole.
func TestGroundSpans(t *testing.T) {
	runs := []ui.Span{{Text: "func "}, {Text: "größe"}, {Text: "()"}}
	asked := []int{}
	got := groundSpans(runs, []textPlace{{2, 7}, {10, 12}}, func(place int) s.Color {
		asked = append(asked, place)
		return colors.found
	})
	var texts []string
	var boxes []uint32
	for _, span := range got {
		texts, boxes = append(texts, span.Text), append(boxes, span.Box)
	}
	if want := []string{"fu", "nc ", "gr", "öße", "()"}; !slices.Equal(texts, want) {
		t.Errorf("the runs are %q, want %q", texts, want)
	}
	if want := []uint32{0, 1, 1, 0, 2}; !slices.Equal(boxes, want) || !slices.Equal(asked, []int{0, 0, 1}) {
		t.Errorf("the runs are of the places %v, want %v, and %v were asked for", boxes, want, asked)
	}
}

// Of lines that were removed and added together, the first took the place of the first.
func TestPartners(t *testing.T) {
	got := partners(diffRows("a\nb1\nb2\nc\nd\n", "a\nB1\nc\nd\ne\n"))
	if want := []string{"", "B1", "", "b1", "", "", ""}; !slices.Equal(got, want) {
		t.Errorf("the lines stand beside %q, want %q", got, want)
	}
}
