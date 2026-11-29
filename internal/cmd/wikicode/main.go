// Command wikicode compiles the Go blocks of the wiki against the code of
// this checkout, and checks that each page says how its blocks are run.
//
//	go run ./internal/cmd/wikicode [repository root]
//
// A block with a package clause, or of imports only, starts a file that the
// page's later blocks join, as the pieces of one file. Any other block is a
// file of its own, with the imports its package names need. A block leaves
// the reader's own names to the reader, so an undefined plain name, an unused
// variable and a return the wrapper does not expect are not errors; any other
// error is, an undefined name in a package included. A block that imports the
// reader's own package is not compiled. A page with a block names a test that
// runs it ("run as a test: `TestName`", which must exist) or says that no
// test runs it. It prints one line per problem, as page:line, and exits 1 if
// there is any, or 2 when it cannot check, as when go build stops before it
// compiles.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const repoModule = "github.com/jinhuang712/gotato"

const (
	// exitBroken is the exit status when the check could not run, apart from
	// 1, a check that found problems.
	exitBroken = 2
	// filePerm and dirPerm are the permissions of the work module's files and
	// folders, which only this process reads.
	filePerm = 0o644
	dirPerm  = 0o755
)

// modules are the repository's modules a block may import, by their folder.
// adapter/mcp is left out: its go.mod asks for a newer Go than the root's,
// which CI runs this check with, and no page has a block that uses it.
var modules = []string{".", "adapter/http"}

// packages maps a package name a block uses to its import path. A name whose
// import differs from its last element gets an import name.
var packages = map[string]string{
	"gotato": repoModule + "/gotato", "ref": repoModule + "/ref", "record": repoModule + "/record",
	"store": repoModule + "/store", "storetest": repoModule + "/store/storetest", "profile": repoModule + "/profile",
	"host": repoModule + "/host", "model": repoModule + "/model", "testkit": repoModule + "/testkit",
	"httpapi": repoModule + "/adapter/http", "mcp": repoModule + "/adapter/mcp",
	"bytes": "bytes", "context": "context", "errors": "errors", "fmt": "fmt", "io": "io", "iter": "iter",
	"json": "encoding/json", "log": "log", "maps": "maps", "math": "math", "os": "os", "signal": "os/signal",
	"slices": "slices", "slog": "log/slog", "sort": "sort", "strconv": "strconv", "strings": "strings",
	"sync": "sync", "atomic": "sync/atomic", "syscall": "syscall", "testing": "testing", "time": "time",
	"http": "net/http", "httptest": "net/http/httptest", "url": "net/url", "filepath": "path/filepath",
	"netip": "net/netip", "sql": "database/sql", "base64": "encoding/base64", "hex": "encoding/hex",
	"bufio": "bufio", "regexp": "regexp", "reflect": "reflect", "runtime": "runtime", "utf8": "unicode/utf8",
	"cmp": "cmp", "sha256": "crypto/sha256",
}

// forgiven are the compiler's messages about what a page leaves to the reader.
var forgiven = regexp.MustCompile(`^undefined: [A-Za-z_]\w*$|declared and not used|` +
	`too many return values|not enough return values|missing return|redeclared in this block|` +
	`other declaration of|label \w+ defined and not used`)

// runStatement is how a page names the test that runs its blocks.
var runStatement = regexp.MustCompile("run as a test: `(\\w+)`")

type block struct {
	page  string // the page, relative to the repository root
	line  int    // the page's line of the block's first line of code
	code  string
	file  string // the generated file, relative to the work module
	shift int    // lines the generated file adds before the block's first line
}

func main() {
	root, err := os.Getwd()
	check(err)
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	if run(root, filepath.Join(root, "wiki"), os.Stdout) > 0 {
		os.Exit(1)
	}
}

// run checks the pages under wiki against the code of the repository at
// root, prints what it finds to out, and returns the number of problems.
func run(root, wiki string, out io.Writer) int {
	blocks, pages := readWiki(root, wiki)
	problems := pageProblems(root, pages)
	work, err := os.MkdirTemp("", "wikicode")
	check(err)
	defer func() {
		if err := os.RemoveAll(work); err != nil {
			fmt.Fprintln(os.Stderr, "wikicode:", err)
		}
	}()
	writeModule(root, work)
	l := &layout{joined: map[string]*genFile{}}
	for i := range blocks {
		note, problem := l.place(i, &blocks[i])
		if note != "" {
			fmt.Fprintln(out, note)
		}
		if problem != "" {
			problems = append(problems, problem)
		}
	}
	l.write(work)
	compiled, err := compile(work, blocks)
	check(err)
	problems = append(problems, compiled...)
	for _, p := range problems {
		fmt.Fprintln(out, p)
	}
	fmt.Fprintf(out, "wikicode: %d blocks on %d pages, %d problems\n", len(blocks), len(pages), len(problems))
	return len(problems)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "wikicode:", err)
		os.Exit(exitBroken)
	}
}

// readWiki returns the Go blocks of every page under wiki, and the text of
// each page that has one, by its path from root.
func readWiki(root, wiki string) ([]block, map[string]string) {
	var blocks []block
	pages := map[string]string{}
	err := filepath.WalkDir(wiki, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") || d.Name() == "_template.md" {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		page, _ := filepath.Rel(root, path)
		found := blocksOf(page, string(text))
		if len(found) > 0 {
			pages[page] = string(text)
		}
		blocks = append(blocks, found...)
		return nil
	})
	check(err)
	return blocks, pages
}

// blocksOf returns the ```go blocks of one page.
func blocksOf(page, text string) []block {
	var out []block
	var code []string
	start, in := 0, false
	scanner := bufio.NewScanner(strings.NewReader(text))
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		switch {
		case !in && strings.TrimSpace(line) == "```go":
			in, start, code = true, n+1, nil
		case in && strings.TrimSpace(line) == "```":
			in = false
			out = append(out, block{page: page, line: start, code: strings.Join(code, "\n")})
		case in:
			code = append(code, line)
		}
	}
	return out
}

// pageProblems checks that each page names a test that exists, or says that
// no test runs its blocks.
func pageProblems(root string, pages map[string]string) []string {
	tests := testNames(root)
	var out []string
	for _, page := range sortedKeys(pages) {
		text := pages[page]
		named := runStatement.FindAllStringSubmatch(text, -1)
		for _, m := range named {
			if !tests[m[1]] {
				out = append(out, fmt.Sprintf("%s: names %s, which no test file declares", page, m[1]))
			}
		}
		if len(named) == 0 && !strings.Contains(text, "not been run") && !strings.Contains(text, "no test runs") {
			out = append(out, page+": names no test that runs its blocks, and does not say that no test runs them")
		}
	}
	return out
}

// testNames returns the names of the test and example functions of the
// repository's tracked test files.
func testNames(root string) map[string]bool {
	out, err := exec.Command("git", "-C", root, "grep", "-hoE", `^func (Test|Example)[A-Za-z0-9_]*`, "--", "*_test.go").Output()
	check(err)
	names := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		if name, ok := strings.CutPrefix(line, "func "); ok {
			names[name] = true
		}
	}
	return names
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// writeModule writes the work module, which requires the repository's
// modules from this checkout.
func writeModule(root, work string) {
	var mod, sums bytes.Buffer
	goLine := "go 1.24"
	fmt.Fprintf(&mod, "module wikicode\n\n")
	for _, m := range modules {
		path := strings.TrimSuffix(repoModule+"/"+m, "/.")
		dir := filepath.Join(root, m)
		fmt.Fprintf(&mod, "require %s v0.0.0\nreplace %s => %s\n", path, path, dir)
		text, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		check(err)
		if line := goVersion(string(text)); line > goLine {
			goLine = line
		}
		sum, err := os.ReadFile(filepath.Join(dir, "go.sum"))
		check(err)
		sums.Write(sum)
	}
	fmt.Fprintf(&mod, "\n%s\n", goLine)
	check(os.WriteFile(filepath.Join(work, "go.mod"), mod.Bytes(), filePerm))
	check(os.WriteFile(filepath.Join(work, "go.sum"), sums.Bytes(), filePerm))
}

func goVersion(goMod string) string {
	for line := range strings.SplitSeq(goMod, "\n") {
		if strings.HasPrefix(line, "go ") {
			return line
		}
	}
	return ""
}

// genFile is a file of the work module, made of one block, or of the blocks
// of a page that are the pieces of one file.
type genFile struct {
	path  string
	text  strings.Builder
	lines int
}

// add appends text, and returns how many lines come before it.
func (g *genFile) add(text string) int {
	at := g.lines
	g.text.WriteString(text)
	g.lines += strings.Count(text, "\n")
	return at
}

// layout places the blocks in the files of the work module.
type layout struct {
	files  []*genFile
	joined map[string]*genFile // the file a page's later blocks join
}

func (l *layout) newFile(path string) *genFile {
	g := &genFile{path: path}
	l.files = append(l.files, g)
	return g
}

// write writes every file into the work module.
func (l *layout) write(work string) {
	for _, g := range l.files {
		check(os.MkdirAll(filepath.Join(work, filepath.Dir(g.path)), dirPerm))
		check(os.WriteFile(filepath.Join(work, g.path), []byte(g.text.String()), filePerm))
	}
}

// place puts one block into a file, and returns a note when the block is
// not compiled, or a problem. A block with a package clause, or of imports
// only, starts a file that the page's later blocks join, as the pieces of
// one file. Any other block is a file of its own in its page's package, with
// the imports it names: declarations, one value, declarations then
// statements, or the fields of a struct literal. A wrapper goes at the start
// of the block's first line and after its last, so its lines keep their order.
func (l *layout) place(i int, b *block) (note, problem string) {
	dir, pkg := "b"+strconv.Itoa(i), "p"+pageID(b.page)
	if file, err := parser.ParseFile(token.NewFileSet(), "", b.code, parser.ImportsOnly); err == nil {
		return l.start(b, file, "", dir), ""
	}
	clause := "package " + pkg + "\n"
	if file, err := parser.ParseFile(token.NewFileSet(), "", clause+b.code, 0); err == nil && importsOnly(file) {
		return l.start(b, file, clause, dir), ""
	}
	for _, body := range bodies(strings.Split(b.code, "\n")) {
		file, err := parser.ParseFile(token.NewFileSet(), "", clause+body, 0)
		if err != nil {
			continue
		}
		if path := foreignImport(file); path != "" {
			return notCompiled(b, path), ""
		}
		g := l.joined[b.page]
		if g == nil {
			g = l.newFile(filepath.Join(pkg, dir+".go"))
			g.add(clause + imports(file))
		}
		b.file, b.shift = g.path, g.add(body)
		return "", ""
	}
	return "", fmt.Sprintf("%s:%d: the block is neither declarations, one value, statements nor fields", b.page, b.line)
}

// start begins the file a page's later blocks join, with the clause given
// before the block.
func (l *layout) start(b *block, file *ast.File, clause, dir string) string {
	if path := foreignImport(file); path != "" {
		return notCompiled(b, path)
	}
	g := l.newFile(filepath.Join(dir, "b.go"))
	g.add(clause)
	b.file, b.shift = g.path, g.add(b.code+"\n")
	l.joined[b.page] = g
	return ""
}

func notCompiled(b *block, path string) string {
	return fmt.Sprintf("%s:%d: not compiled: it imports %s, the reader's own package", b.page, b.line, path)
}

// importsOnly reports whether a file declares nothing but its imports.
func importsOnly(file *ast.File) bool {
	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); !ok || gen.Tok != token.IMPORT {
			return false
		}
	}
	return len(file.Decls) > 0
}

// pageID names a page's package in the work module: its path, with every
// character that a Go name cannot hold as an underscore.
func pageID(page string) string {
	return nonName.ReplaceAllString(strings.TrimSuffix(page, ".md"), "_")
}

var nonName = regexp.MustCompile(`[^A-Za-z0-9_]`)

// foreignImport returns an import of the file that is outside the repository
// and the standard library, or "".
func foreignImport(file *ast.File) string {
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		first, _, _ := strings.Cut(path, "/")
		if strings.Contains(first, ".") && !strings.HasPrefix(path, repoModule) {
			return path
		}
	}
	return ""
}

// bodies returns the ways to read a block's lines: its declarations, one
// value, its declarations with the statements after them in a function, or
// the fields of a struct literal.
func bodies(lines []string) []string {
	k := slices.IndexFunc(lines, isStatement)
	if k < 0 {
		return []string{strings.Join(lines, "\n") + "\n"}
	}
	stmts := slices.Clone(lines)
	stmts[k] = "func _() { " + stmts[k]
	value := slices.Clone(lines)
	value[0] = "var _ = " + value[0]
	fields := slices.Clone(lines)
	fields[0] = "var _ = fieldsOf{ " + fields[0]
	return []string{strings.Join(value, "\n") + "\n", strings.Join(stmts, "\n") + "\n}\n", strings.Join(fields, "\n") + "\n}\n"}
}

// isStatement reports whether a line starts a statement at the top level:
// it is not indented and does not start a declaration, a comment or the end
// of one.
func isStatement(line string) bool {
	if line == "" || line[0] == ' ' || line[0] == '\t' {
		return false
	}
	for _, p := range []string{"type ", "func ", "var ", "const ", "import ", "//", "/*", "}", ")"} {
		if strings.HasPrefix(line, p) {
			return false
		}
	}
	return true
}

// imports returns the import declaration for the packages a file names and
// neither imports nor declares itself.
func imports(file *ast.File) string {
	have := map[string]bool{}
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		have[filepath.Base(path)] = true
		if spec.Name != nil {
			have[spec.Name.Name] = true
		}
	}
	used := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && packages[id.Name] != "" && !have[id.Name] {
				used[id.Name] = true
			}
		}
		return true
	})
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(used)) {
		fmt.Fprintf(&b, "import %s %q\n", name, packages[name])
	}
	return b.String()
}

// diagnostic is one line of the compiler's output.
var diagnostic = regexp.MustCompile(`^(?:\./)?([^:\s]+\.go):(\d+):\d+: (.*)$`)

// compile builds the work module and returns its errors, at the page's line,
// or an error when the build stops before it compiles.
func compile(work string, blocks []block) ([]string, error) {
	cmd := exec.Command("go", "build", "-gcflags=-e", "./...")
	cmd.Dir, cmd.Env = work, append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	byFile := map[string][]block{}
	for _, b := range blocks {
		byFile[b.file] = append(byFile[b.file], b)
	}
	var problems []string
	compiled := false
	for line := range strings.SplitSeq(string(out), "\n") {
		m := diagnostic.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		compiled = true
		if forgiven.MatchString(m[3]) {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		b, ok := blockAt(byFile[m[1]], n)
		if !ok {
			problems = append(problems, line)
			continue
		}
		problems = append(problems, fmt.Sprintf("%s:%d: %s", b.page, b.line+n-b.shift-1, m[3]))
	}
	// [CONTRACT] check.sh must compile the blocks: a build that stops before it compiles prints no error of a block, and would pass.
	if err != nil && !compiled {
		return nil, fmt.Errorf("go build stopped before it compiled the blocks: %w\n%s", err, bytes.TrimSpace(out))
	}
	return problems, nil
}

// blockAt returns the block of a file that holds the file's line n.
func blockAt(blocks []block, n int) (block, bool) {
	var found block
	ok := false
	for _, b := range blocks {
		if b.shift < n {
			found, ok = b, true
		}
	}
	return found, ok
}
