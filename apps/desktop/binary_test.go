package desktop_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pageOptions are the options of the UI toolkit that open a web page unless
// they set Content, the user interface the toolkit draws itself.
var pageOptions = []string{"WindowOptions", "FlyoutOptions"}

// webPageProblems reports each place where a file of apps/desktop asks the UI
// toolkit for a web page:
// - a name that holds "WebView", as the toolkit's Window.NewWebView and ui.WebView do;
// - a window or a flyout whose options set no Content, which shows a page instead.
func webPageProblems(rel string, file *ast.File) []string {
	var problems []string
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			if strings.Contains(n.Sel.Name, "WebView") {
				problems = append(problems, rel+" names "+n.Sel.Name+"; every screen is native UI drawn in Go")
			}
		case *ast.CompositeLit:
			if name := pageOptionsWithNoContent(n); name != "" {
				problems = append(problems, rel+" builds "+name+" with no Content, which shows a web page")
			}
		}
		return true
	})
	return problems
}

// pageOptionsWithNoContent names the options a literal builds when they are
// one of pageOptions and set no Content, and is empty otherwise.
func pageOptionsWithNoContent(lit *ast.CompositeLit) string {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok || !slices.Contains(pageOptions, sel.Sel.Name) {
		return ""
	}
	for _, elt := range lit.Elts {
		pair, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "Content" {
			return ""
		}
	}
	return sel.Sel.Name
}

// TestTheAppOpensNoWebPage holds the half of R1: One binary with no cgo and no
// webview that the source shows: no file the app ships asks the UI toolkit for
// a web page. Building with -tags mygo_nowebview leaves the toolkit's own
// webview code out of the binary as well (since MyGo v1.0.0-beta.11).
func TestTheAppOpensNoWebPage(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
	eachGoFile(t, root, func(rel, path string) error {
		if strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, problem := range webPageProblems(rel, parsed) {
			t.Error(problem)
		}
		return nil
	})
}

// TestWebPageProblemsFindsEachWayToAPage checks the rule itself.
func TestWebPageProblemsFindsEachWayToAPage(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"a window of native UI", `var _ = mygo.NewWindow(mygo.WindowOptions{Title: "Gotato", Content: ui.View(view)})`, 0},
		{"a window with no Content", `var _ = mygo.NewWindow(mygo.WindowOptions{Title: "Gotato"})`, 1},
		{"a window of a page", `var _ = mygo.NewWindow(mygo.WindowOptions{URL: "/"})`, 1},
		{"a flyout of native UI", `var _ = mygo.FlyoutOptions{Content: ui.View(view)}`, 0},
		{"a flyout of a page", `var _ = mygo.FlyoutOptions{URL: "/menu"}`, 1},
		{"a web view made", `var _, _ = win.NewWebView(mygo.WebViewOptions{URL: "/docs"})`, 2},
		{"a web view placed", `func view() { ui.WebView(docs) }`, 1},
		{"other options", `var _ = mygo.MessageOptions{Title: "Gotato"}`, 0},
	}
	for _, tc := range cases {
		parsed, err := parser.ParseFile(token.NewFileSet(), "window.go", "package window\n"+tc.body, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := webPageProblems("window.go", parsed); len(got) != tc.want {
			t.Errorf("%s: got %d problems (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}

// TestTheAppBuildsWithNoCgo holds the other half of R1: One binary with no cgo
// and no webview: the command that is the window and its Daemon builds as one
// binary with cgo turned off.
func TestTheAppBuildsWithNoCgo(t *testing.T) {
	build := exec.Command("go", "build", "-tags", "mygo_nowebview", "-o", filepath.Join(t.TempDir(), "gotato-desktop"), "./cmd/gotato-desktop")
	build.Dir = moduleRoot(t)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the app with no cgo: %v\n%s", err, out)
	}
}
