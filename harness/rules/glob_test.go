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
		if got := matchGlob(tc.pat, tc.path); got != tc.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", tc.pat, tc.path, got, tc.want)
		}
	}
}

func TestMatchPathRespectsLayerBoundaries(t *testing.T) {
	wsRule := Rule{
		Slug: "desktop-go", Layer: LayerWorkspace, Source: "/repo",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"apps/desktop/**/*.go"}, Body: "Desktop Go rule",
	}
	if !MatchPathInRoots(wsRule, []string{"/repo"}, "/repo/apps/desktop/window/app.go") {
		t.Fatal("expected workspace rule to match file inside repo")
	}
	if MatchPathInRoots(wsRule, []string{"/repo"}, "/other/apps/desktop/window/app.go") {
		t.Fatal("workspace rule must not match file outside its root")
	}
	globalRule := Rule{
		Slug: "go-tests", Layer: LayerGlobal, Source: "/global",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"**/*_test.go"}, Body: "Test rule",
	}
	if !MatchPathInRoots(globalRule, []string{"/repo"}, "/repo/harness/rules/glob_test.go") {
		t.Fatal("expected global rule to match relative path in workspace")
	}
	if !MatchPathInRoots(globalRule, nil, "/tmp/scratch/foo_test.go") {
		t.Fatal("expected global rule to match when unbound")
	}

	// Global single-segment glob must NOT fall back to basename for files inside a workspace.
	topGo := Rule{
		Slug: "top-go", Layer: LayerGlobal, Source: "/global",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"*.go"}, Body: "Top-level Go only",
	}
	if !MatchPathInRoots(topGo, []string{"/repo"}, "/repo/main.go") {
		t.Fatal("expected *.go to match top-level /repo/main.go")
	}
	if MatchPathInRoots(topGo, []string{"/repo"}, "/repo/sub/main.go") {
		t.Fatal("*.go must not fall back to basename for nested workspace file /repo/sub/main.go")
	}
	if !MatchPathInRoots(topGo, []string{"/repo"}, "/tmp/outside/main.go") {
		t.Fatal("expected *.go to match outside-workspace path via basename fallback")
	}
}

func TestMatchPathInRootsForNamedWorkspaceBoundFolders(t *testing.T) {
	roots := []string{"/repoA", "/repoB"}
	wsRule := Rule{
		Slug: "go-src", Layer: LayerWorkspace, Source: "/cfg/workspaces/myws",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"src/**/*.go"}, Body: "Workspace rule",
	}
	if !MatchPathInRoots(wsRule, roots, "/repoA/src/app/main.go") {
		t.Fatal("expected named Workspace rule to match file in bound root /repoA")
	}
	if !MatchPathInRoots(wsRule, roots, "/repoB/src/pkg/util.go") {
		t.Fatal("expected named Workspace rule to match file in bound root /repoB")
	}
	if MatchPathInRoots(wsRule, roots, "/other/src/app/main.go") {
		t.Fatal("named Workspace rule must not match file outside bound roots")
	}

	folderRule := Rule{
		Slug: "a-only", Layer: LayerFolder, Source: "/repoA",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"src/**/*.go"}, Body: "Folder A rule",
	}
	if !MatchPathInRoots(folderRule, roots, "/repoA/src/app/main.go") {
		t.Fatal("expected folder rule to match its own root")
	}
	if MatchPathInRoots(folderRule, roots, "/repoB/src/app/main.go") {
		t.Fatal("folder rule must not match sibling bound root")
	}

	globalTop := Rule{
		Slug: "top-go", Layer: LayerGlobal, Source: "/global",
		Required: true, Priority: PriorityNormal, Enabled: true,
		Paths: []string{"*.go"}, Body: "Global top-level",
	}
	if MatchPathInRoots(globalTop, roots, "/repoA/sub/main.go") {
		t.Fatal("global *.go must not match nested file in bound root")
	}
	if !MatchPathInRoots(globalTop, roots, "/repoB/main.go") {
		t.Fatal("expected global *.go to match top-level file in bound root")
	}
}
