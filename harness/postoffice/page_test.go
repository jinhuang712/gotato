package postoffice_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The page of every kind of Event and of notice is held to the code here: a
// kind the code gains or loses, a kind that changes its class or its layer, a
// notice the table gains, and a fixed text that changes each fail a test
// until the page says the same.

// repository is the repository's root, from this package's folder.
var repository = filepath.Join("..", "..")

// readPage reads the page.
func readPage(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repository, "docs", "harness", "specs", "events-and-notices.md"))
	if err != nil {
		t.Fatalf("read the page: %v", err)
	}
	return string(data)
}

// section returns the text of the page under a heading of the second level.
func section(t *testing.T, page, heading string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, "\n## "+heading+"\n")
	if !found {
		t.Fatalf("the page has no section %q", heading)
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

// rows returns the cells of each row of a section's table, without its
// header.
func rows(text string) [][]string {
	var out [][]string
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		out = append(out, cells)
	}
	// The header and the line under it.
	return out[min(2, len(out)):]
}

// ticked finds each name a text writes as code.
var ticked = regexp.MustCompile("`([a-z_]+)`")

// names returns the names a text writes as code, in order.
func names(text string) []string {
	var out []string
	for _, match := range ticked.FindAllStringSubmatch(text, -1) {
		out = append(out, match[1])
	}
	return out
}

// firstCells returns the names in the first cell of each row of a section.
func firstCells(text string) []string {
	var out []string
	for _, row := range rows(text) {
		out = append(out, names(row[0])...)
	}
	return out
}

// codeEvents is what the code says of each kind of Event.
type codeEvents struct {
	// class is each kind's class: stored, delta or instance.
	class map[string]string
	// layer is each stored kind's layer: fact or log.
	layer map[string]string
}

// kindsOf returns the kinds whose value in a map is want, sorted.
func kindsOf(values map[string]string, want string) []string {
	var out []string
	for kind, value := range values {
		if value == want {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

// parseSource parses a Go file of the repository.
func parseSource(t *testing.T, path ...string) *ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(append([]string{repository}, path...)...), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", filepath.Join(path...), err)
	}
	return file
}

// kindConstants reads the constants of a file that name a kind of Event,
// each with its value: EventKindRunStarted is "run_started".
func kindConstants(file *ast.File) map[string]string {
	out := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if !strings.HasPrefix(name.Name, "EventKind") || i >= len(spec.Values) {
				continue
			}
			if literal, ok := spec.Values[i].(*ast.BasicLit); ok && literal.Kind == token.STRING {
				value, _ := strconv.Unquote(literal.Value)
				out[name.Name] = value
			}
		}
		return true
	})
	return out
}

// lastName is the name an expression ends with: the constant of core.EventKindRunStarted.
func lastName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.StarExpr:
		return lastName(e.X)
	}
	return ""
}

// returned reads, for each type of a file, the constant that its method of
// one statement returns: the kind of its Kind, or the class of its Class.
func returned(file *ast.File, method string) map[string]string {
	out := map[string]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != method || fn.Recv == nil || fn.Body == nil || len(fn.Body.List) != 1 {
			continue
		}
		if ret, ok := fn.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			out[lastName(fn.Recv.List[0].Type)] = lastName(ret.Results[0])
		}
	}
	return out
}

// classes reads the class of each kind of Event a file declares, from the
// Kind and the Class of each of its Event types.
func classes(t *testing.T, file *ast.File, into map[string]string) {
	t.Helper()
	constants, kinds, class := kindConstants(file), returned(file, "Kind"), returned(file, "Class")
	seen := 0
	for typ, constant := range kinds {
		kind, ok := constants[constant]
		if !ok {
			continue
		}
		seen++
		into[kind] = strings.ToLower(strings.TrimPrefix(class[typ], "EventClass"))
	}
	if seen != len(constants) {
		t.Fatalf("%s: %d kinds are constants, and %d have a type that names one", file.Name.Name, len(constants), seen)
	}
}

// layers reads the layer the Record gives each stored kind, from the map
// that is the only place that says it.
func layers(t *testing.T, constants map[string]string) map[string]string {
	t.Helper()
	out := map[string]string{}
	ast.Inspect(parseSource(t, "runtime", "record", "entry.go"), func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "storedLayers" || len(spec.Values) != 1 {
			return true
		}
		literal, ok := spec.Values[0].(*ast.CompositeLit)
		if !ok {
			return false
		}
		for _, element := range literal.Elts {
			if pair, ok := element.(*ast.KeyValueExpr); ok {
				out[constants[lastName(pair.Key)]] = strings.ToLower(strings.TrimPrefix(lastName(pair.Value), "Layer"))
			}
		}
		return false
	})
	if len(out) == 0 {
		t.Fatal("found no layer of a stored kind in runtime/record/entry.go")
	}
	return out
}

// readCode reads every kind of Event from the code of the agent, the host
// and the Record.
func readCode(t *testing.T) codeEvents {
	t.Helper()
	agent := parseSource(t, "core", "eventkinds.go")
	code := codeEvents{class: map[string]string{}}
	classes(t, agent, code.class)
	classes(t, parseSource(t, "runtime", "host", "events.go"), code.class)
	code.layer = layers(t, kindConstants(agent))
	return code
}

// same fails when the page and the code name different kinds.
func same(t *testing.T, what string, page, code []string) {
	t.Helper()
	page = slices.Clone(page)
	slices.Sort(page)
	if !slices.Equal(page, code) {
		t.Errorf("%s:\n the page %v\n the code %v", what, page, code)
	}
}

// says fails when a text lacks a phrase.
func says(t *testing.T, where, text, phrase string) {
	t.Helper()
	if !strings.Contains(text, phrase) {
		t.Errorf("%s does not say %q", where, phrase)
	}
}

// TestThePageListsEveryKindOfEvent holds the page's tables of Events to the
// code: each kind in the table of its class and layer, and the counts the
// page states.
func TestThePageListsEveryKindOfEvent(t *testing.T) {
	page, code := readPage(t), readCode(t)
	facts, logs := kindsOf(code.layer, string(record.LayerFact)), kindsOf(code.layer, string(record.LayerLog))
	stored := kindsOf(code.class, string(core.EventClassStored))
	deltas, instance := kindsOf(code.class, string(core.EventClassDelta)), kindsOf(code.class, string(core.EventClassInstance))
	if len(facts)+len(logs) != len(stored) || len(stored)+len(deltas)+len(instance) != len(code.class) {
		t.Fatalf("the code: %d kinds, %d stored, %d facts, %d log entries, %d deltas, %d of an Instance",
			len(code.class), len(stored), len(facts), len(logs), len(deltas), len(instance))
	}

	factsText := section(t, page, "Stored Events that are facts")
	same(t, "the facts", firstCells(factsText), facts)
	says(t, "the section of the facts", factsText, fmt.Sprintf("these %d kinds", len(facts)))

	logsText := section(t, page, "Stored Events that are log entries")
	same(t, "the log entries", firstCells(logsText), logs)
	says(t, "the section of the log entries", logsText, fmt.Sprintf("these %d kinds", len(logs)))

	var pageDeltas, pageInstance []string
	unstored := section(t, page, "Events that are not stored")
	for _, row := range rows(unstored) {
		says(t, "the row "+row[0], row[0], fmt.Sprintf("(%d)", len(names(row[1]))))
		if strings.HasPrefix(row[0], "delta") {
			pageDeltas = append(pageDeltas, names(row[1])...)
		} else {
			pageInstance = append(pageInstance, names(row[1])...)
		}
	}
	same(t, "the deltas", pageDeltas, deltas)
	same(t, "the Events of an Instance", pageInstance, instance)
	says(t, "the section of the Events that are not stored", unstored, fmt.Sprintf("None of the %d reaches", len(deltas)+len(instance)))

	summary := section(t, page, "TL;DR")
	for _, phrase := range []string{
		fmt.Sprintf("There are %d kinds.", len(code.class)),
		fmt.Sprintf("%d of them are stored", len(stored)),
		fmt.Sprintf("%d facts", len(facts)),
		fmt.Sprintf("%d log entries", len(logs)),
		fmt.Sprintf("%d are deltas", len(deltas)),
		fmt.Sprintf("%d belong to an Instance", len(instance)),
	} {
		says(t, "the summary", summary, phrase)
	}
}

// writers are the page's words for who writes a kind of notice.
var writers = map[string]postoffice.Writer{
	"the runtime": postoffice.WriterRuntime,
	"the harness": postoffice.WriterHarness,
}

// TestThePageListsEveryKindOfNotice holds the page's table of notices to the
// post office's: the same kinds, each with who writes it and what triggers
// it.
func TestThePageListsEveryKindOfNotice(t *testing.T) {
	table := map[string]postoffice.Row{}
	for _, row := range postoffice.Table() {
		table[row.Kind] = row
	}
	var listed []string
	for _, cells := range rows(section(t, readPage(t), "Notices")) {
		kinds := names(cells[0])
		if len(kinds) != 1 {
			// A row with no kind of its own: a notice that is decided and not
			// built, or the kinds of a service.
			continue
		}
		kind := kinds[0]
		listed = append(listed, kind)
		row, ok := table[kind]
		if !ok {
			continue
		}
		if writers[cells[1]] != row.Writer {
			t.Errorf("%s: the page says %q writes it, and the table %s", kind, cells[1], row.Writer)
		}
		source := "a condition: "
		if row.Event != "" {
			source = "an Event: "
		}
		says(t, "the row of "+kind, cells[2], source+row.When)
	}
	same(t, "the kinds of notice", listed, slices.Sorted(maps.Keys(table)))
}

// TestThePageQuotesTheTextsAsTheyAre holds the fixed texts the page quotes
// to the ones the code sends.
func TestThePageQuotesTheTextsAsTheyAre(t *testing.T) {
	page := readPage(t)
	changed, ok := postoffice.ModelChanged("s1", "*the first*", "*the second*")
	if !ok {
		t.Fatal("a change of model built no letter")
	}
	stopped, ok := postoffice.RunStopped(core.RunEnded{Status: core.RunStatusCanceled})
	if !ok {
		t.Fatal("a Run that ended as canceled built no letter")
	}
	rewound, ok := postoffice.SessionRewound("s1", 0, nil, []core.Event{core.ToolStarted{Number: 1}})
	if !ok {
		t.Fatal("a Session that went back past a tool call built no letter")
	}
	offered := offeredTexts()
	for name, text := range map[string]string{
		"the notice session_rewound":                       rewound.Text.String(),
		"the notice run_stopped":                           stopped.Text.String(),
		"the notice continue, after a reply with no text":  core.TruncatedContinuationText,
		"the notice continue, after a reply cut mid-text":  core.TruncatedContinuationMidText,
		"the notice model_changed":                         changed.Text.String(),
		"the notice rules_changed":                         rulesText("*the path*", "*added, changed or removed*"),
		"the notice skill_changed":                         skillText(postoffice.SkillChange{Name: "*the name*", Kind: "*changed or removed*"}),
		"the notice skill_changed (added)":                 skillText(postoffice.SkillChange{Name: "*the name*", Kind: postoffice.ChangeAdded, Description: "*the description*"}),
		"the notice tools_offered (Gotato's own)":          offered[0],
		"the notice tools_offered (MCP servers)":           offered[1],
		"the notice tools_offered (changed)":               offered[2],
		"the notice tools_offered (gone)":                  offered[3],
		"the result of a call that an Instance's stop cut": record.StoppedToolResult,
	} {
		says(t, "the page, of "+name+",", page, `"`+text+`"`)
	}
}

func firstLine(letter postoffice.Letter) string {
	line, _, _ := strings.Cut(letter.Text.String(), "\n")
	return line
}

func rulesText(path string, kind postoffice.ChangeKind) string {
	letter, _ := postoffice.RulesChanged("s1", []postoffice.InstructionsChange{{Path: path, Kind: kind}}, nil)
	return firstLine(letter)
}

func skillText(change postoffice.SkillChange) string {
	letter, _ := postoffice.SkillsChanged("s1", []postoffice.SkillChange{change})
	return firstLine(letter)
}

// offeredTexts are the words of a tools_offered notice before its definitions:
// of Gotato's own tools, of MCP tools, of a change, and of a tool that went.
func offeredTexts() [4]string {
	first := func(scope postoffice.OfferScope, told map[string]string, now ...postoffice.Offer) string {
		letter, _ := postoffice.ToolsOffered("s1", scope, told, now)
		return firstLine(letter)
	}
	const old, mcp = "web_search", "*server*.*tool*"
	return [4]string{
		first(postoffice.InternalOffers, nil, postoffice.Offer{Name: old, Line: "{}"}),
		first(postoffice.ExternalOffers, nil, postoffice.Offer{Name: mcp, Line: "{}"}),
		first(postoffice.InternalOffers, map[string]string{old: "{}"}, postoffice.Offer{Name: old, Line: `{"new":1}`}),
		first(postoffice.ExternalOffers, map[string]string{mcp: "{}"}),
	}
}
