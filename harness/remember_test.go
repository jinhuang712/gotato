package harness

import (
	"strings"
	"testing"
)

func TestParseRememberSlash(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in       string
		wantOK   bool
		wantNote string
	}{
		{"/remember", true, ""},
		{"  /remember  ", true, ""},
		{"/remember never use emoji", true, "never use emoji"},
		{"/remember\nkeep replies short", true, "keep replies short"},
		{"/remember\u3000不要用emoji", true, "不要用emoji"},
		{"/remember\u00a0plain text", true, "plain text"},
		{"/remembering something", false, ""},
		{"/remember-me", false, ""},
		{"please /remember this", false, ""},
	}
	for _, tc := range cases {
		note, ok := parseRememberSlash(tc.in)
		if ok != tc.wantOK || note != tc.wantNote {
			t.Errorf("parseRememberSlash(%q) = (%q, %v), want (%q, %v)", tc.in, note, ok, tc.wantNote, tc.wantOK)
		}
	}
}

func TestRememberInstructionsReflectWorkspaceBinding(t *testing.T) {
	t.Parallel()
	unbound := rememberInstructions("avoid emoji", "")
	if !strings.Contains(unbound, `scope="global"`) || !strings.Contains(unbound, "after /remember") {
		t.Fatalf("unbound prompt missing expected guidance:\n%s", unbound)
	}
	bound := rememberInstructions("", "/tmp/repo")
	if !strings.Contains(bound, "/tmp/repo") || !strings.Contains(bound, `scope="workspace"`) || strings.Contains(bound, "after /remember") {
		t.Fatalf("bound prompt missing expected guidance:\n%s", bound)
	}
}
