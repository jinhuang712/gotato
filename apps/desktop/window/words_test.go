package window

import "testing"

// A short path is written whole, and a long one by its last two names.
func TestBriefKeepsTheEndOfALongPath(t *testing.T) {
	for path, want := range map[string]string{
		"~/dev/projects/gotato": "~/dev/projects/gotato",
		"/var/folders/zs/hzg86f9d11j5xltb28qtt4pr0000gn/T/work/002": "\u2026/work/002",
		"averyveryveryveryveryveryveryveryveryverylongsinglename":   "averyveryveryveryveryveryveryveryveryverylongsinglename",
	} {
		if got := brief(path); got != want {
			t.Errorf("brief(%q) = %q, want %q", path, got, want)
		}
	}
}
