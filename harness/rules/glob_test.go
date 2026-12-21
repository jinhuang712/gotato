package rules

import "testing"

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pat  string
		path string
		want bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "a/main.go", false},
		{"**/*.go", "main.go", true},
		{"**/*.go", "a/b/c/main.go", true},
		{"apps/desktop/**", "apps/desktop/main.go", true},
		{"apps/desktop/**", "apps/desktop/window/app.go", true},
		{"apps/desktop/**", "apps/other/main.go", false},
		{"harness/**/test_*.go", "harness/test_a.go", true},
		{"harness/**/test_*.go", "harness/rules/sub/test_b.go", true},
		{"docs/?/readme.md", "docs/a/readme.md", true},
		{"docs/?/readme.md", "docs/ab/readme.md", false},
		{"**", "anything/at/all.txt", true},
	}
	for _, tc := range cases {
		if got := MatchGlob(tc.pat, tc.path); got != tc.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", tc.pat, tc.path, got, tc.want)
		}
	}
}

func TestMatchPathRespectsLayerBoundaries(t *testing.T) {
	wsRule := Rule{
		Slug: "desktop-go", Layer: LayerWorkspace, Source: "/repo",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"apps/desktop/**/*.go"}, Body: "Desktop Go rule",
	}
	if !MatchPath(wsRule, "/repo", "/repo/apps/desktop/window/app.go") {
		t.Fatal("expected workspace rule to match file inside repo")
	}
	if MatchPath(wsRule, "/repo", "/other/apps/desktop/window/app.go") {
		t.Fatal("workspace rule must not match file outside its root")
	}
	globalRule := Rule{
		Slug: "go-tests", Layer: LayerGlobal, Source: "/global",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"**/*_test.go"}, Body: "Test rule",
	}
	if !MatchPath(globalRule, "/repo", "/repo/harness/rules/glob_test.go") {
		t.Fatal("expected global rule to match relative path in workspace")
	}
	if !MatchPath(globalRule, "", "/tmp/scratch/foo_test.go") {
		t.Fatal("expected global rule to match when unbound")
	}
}
