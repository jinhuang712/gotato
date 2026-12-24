package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const host = "example.org"

// serve makes the test's site answer every request with a body of a type.
func (r *rig) serve(contentType, body string) {
	r.hosts[host] = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write([]byte(body))
	}
}

func page(url string) contract.WebFetchArgs { return contract.WebFetchArgs{URL: url} }

// A page comes back as Markdown: its title, the text of its main part with
// whole links, its table, and nothing of its menus and scripts.
func TestAPageIsReadAsMarkdown(t *testing.T) {
	r := newRig(t)
	r.serve("text/html; charset=utf-8", `<html><head><title> The  lease </title><style>.x{}</style></head><body>
		<nav><a href="/home">Menu</a></nav>
		<main><h1>Notice</h1><p>Give <b>three months</b>, see <a href="/law#2">the law</a>.</p>
		<table><tr><th>Year</th><th>Rent</th></tr><tr><td>2026</td><td>900</td></tr></table>
		<img src="data:image/png;base64,AAAA" alt="a chart of rents"><script>track()</script>`+strings.Repeat("<p>More text of the page.</p>", 20)+`</main>
		<footer>Imprint</footer></body></html>`)
	text := r.call(contract.ToolWebFetch, page("https://example.org/lease"), models.ToolResultStatusOK)
	wants(t, text, "https://example.org/lease\nThe lease\n\n", "# Notice", "**three months**", "[the law](https://example.org/law#2)", "a chart of rents")
	if !regexp.MustCompile(`\| *2026 *\| *900 *\|`).MatchString(text) {
		t.Errorf("the table is not a table:\n%s", text)
	}
	lacks(t, text, "Menu", "Imprint", "track()", ".x{}", "base64")
}

// A page with no main part is read whole, and one whose main part is an empty
// shell too.
func TestAPageWithNoMainPart(t *testing.T) {
	for _, body := range []string{`<h1>Plain</h1><p>All of it.</p>`, `<main></main><div><h1>Plain</h1><p>All of it.</p></div>`} {
		r := newRig(t)
		r.serve("text/html", "<html><body>"+body+"</body></html>")
		wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), "# Plain", "All of it.")
	}
}

// A page in the older encoding of Chinese sites is read as text.
func TestAPageInAnotherEncoding(t *testing.T) {
	r := newRig(t)
	r.serve("text/html; charset=gb2312", "<html><body><p>\xb8\xf6\xc8\xcb\xcb\xf9\xb5\xc3\xcb\xb0</p></body></html>")
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), "个人所得税")
}

// A text that names no encoding and is UTF-8 throughout is read as that, however
// late its first letter outside ASCII comes.
func TestAUTF8TextThatNamesNoEncoding(t *testing.T) {
	const late = "café 中文"
	lead := strings.Repeat("x", 1100)
	for contentType, body := range map[string]string{
		"application/json": `{"a": "` + lead + `", "b": "` + late + `"}`,
		"text/plain":       lead + late,
		"text/html":        "<html><body><p>" + lead + "</p><p>" + late + "</p></body></html>",
	} {
		r := newRig(t)
		r.serve(contentType, body)
		wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), late)
	}
}

// An encoding that a page names holds, and a site that states no type names none.
func TestAPageNamesItsEncoding(t *testing.T) {
	const own = "<html><head><meta charset=gb2312></head><body><p>\xb8\xf6\xc8\xcb\xcb\xf9\xb5\xc3\xcb\xb0</p></body></html>"
	for _, contentType := range []string{"text/html", ""} {
		r := newRig(t)
		r.hosts[host] = func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Type"] = []string{contentType}
			_, _ = w.Write([]byte(own))
		}
		wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), "个人所得税")
	}
	r := newRig(t)
	r.serve("text/plain", "caf\xe9")
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), "café")
}

// The links of a page count from the base address it states, which itself may be
// relative, and from the page's own when it states none that can be read.
func TestLinksCountFromTheBaseOfThePage(t *testing.T) {
	for head, want := range map[string]string{
		`<base href="https://docs.example.org/v2/">`:         "https://docs.example.org/v2/two.html",
		`<base target="_blank"><base href="/docs/v2/">`:      "https://example.org/docs/v2/two.html",
		`<base href="http://%zz/"><title>no address</title>`: "https://example.org/a/b/two.html",
		"": "https://example.org/a/b/two.html",
	} {
		r := newRig(t)
		r.serve("text/html", "<html><head>"+head+`</head><body><p>See <a href="two.html">two</a>.</p></body></html>`)
		wants(t, r.call(contract.ToolWebFetch, page("https://example.org/a/b/one.html"), models.ToolResultStatusOK), "[two]("+want+")")
	}
}

// A page that shows its text only in a browser is said to.
func TestAPageDrawnByScripts(t *testing.T) {
	r := newRig(t)
	r.serve("text/html", `<html><body><div id="root"></div><script src="/app.js"></script></body></html>`)
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK), "needs a browser")
}

// A text that is no page comes back as it is.
func TestATextIsReadAsItIs(t *testing.T) {
	r := newRig(t)
	r.serve("application/json", `{"a": "<b>"}`)
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org/a.json"), models.ToolResultStatusOK), `{"a": "<b>"}`)
}

// Of a long page the start comes back, with the file that holds all of it and
// the line to read on from.
func TestALongPageIsKeptWhole(t *testing.T) {
	r := newRig(t)
	var body strings.Builder
	for n := range 3000 {
		fmt.Fprintf(&body, "line %d\n", n+1)
	}
	r.serve("text/plain", body.String())
	text := r.call(contract.ToolWebFetch, page("https://example.org/long.txt"), models.ToolResultStatusOK)
	note := regexp.MustCompile(`\[Cut here: .* Read on with read, offset=(\d+), path (\S+)\]`).FindStringSubmatch(text)
	if len(text) > pageBytes+1024 || note == nil {
		t.Fatalf("the page was not cut as a long one is, at %d bytes:\n%.200s", len(text), text)
	}
	saved, err := os.ReadFile(note[2])
	if err != nil || string(saved) != body.String() || !strings.HasPrefix(note[2], r.scratch) {
		t.Fatalf("the file %s does not hold the page: %v", note[2], err)
	}
	if strings.Contains(text, "line "+note[1]+"\n") {
		t.Errorf("line %s is in the result and read again", note[1])
	}
}

// What is no text is saved as a file for the other tools.
func TestAFileIsSaved(t *testing.T) {
	r := newRig(t)
	r.serve("application/pdf", "%PDF-1.7 \x00\x01")
	text := r.call(contract.ToolWebFetch, page("https://example.org/a%20lease.pdf"), models.ToolResultStatusOK)
	wants(t, text, "application/pdf", ".pdf")
	path := regexp.MustCompile(regexp.QuoteMeta(r.scratch) + `\S+\.pdf`).FindString(text)
	if saved, err := os.ReadFile(path); err != nil || string(saved) != "%PDF-1.7 \x00\x01" {
		t.Errorf("the file was not saved whole: %q, %v", saved, err)
	}
}

// A page that cannot be had goes back to the model as a failed result.
func TestAPageThatCannotBeHad(t *testing.T) {
	r := newRig(t)
	r.hosts[host] = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "members only", http.StatusForbidden) }
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusFailed), "403", "members only")
	for _, url := range []string{"", "file:///etc/passwd", "ftp://example.org/x", "https://"} {
		wants(t, r.call(contract.ToolWebFetch, page(url), models.ToolResultStatusFailed), "http")
	}
	r.serve("text/plain", strings.Repeat("x", maxDownloadBytes+1))
	wants(t, r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusFailed), "larger than")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.web.client.Transport = http.DefaultTransport
	if _, err := r.execute(ctx, contract.ToolWebFetch, page("https://example.org")); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped fetch returned %v, want context.Canceled", err)
	}
}

// An address with no scheme is taken as https, and a redirect is followed and
// named.
func TestAnAddressAsAPersonWritesIt(t *testing.T) {
	r := newRig(t)
	r.hosts[host] = func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/new" {
			http.Redirect(w, request, "/new", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("moved here"))
	}
	wants(t, r.call(contract.ToolWebFetch, page("example.org/old"), models.ToolResultStatusOK), "https://example.org/new", "moved here")
}

// A long list of links goes after the text, a mark beside a heading goes, and
// a link within the page is text, so the part the model reads first is the
// page's own.
func TestLinksStayOutOfTheWay(t *testing.T) {
	r := newRig(t)
	var menu strings.Builder
	for n := range manyLinks {
		fmt.Fprintf(&menu, `<li><a href="/%d" title="Title %d">Language %d</a></li>`, n, n, n)
	}
	r.serve("text/html", `<html><body><ul>`+menu.String()+`</ul><h1>Potato<a href="#potato">¶</a></h1>
		<p>It is a <a href="#tuber">tuber</a>. <a href="javascript:void(0)">Share</a> <a href="/empty"></a></p>
		<ol><li><a href="/a">One</a></li></ol></body></html>`)
	text := r.call(contract.ToolWebFetch, page("https://example.org"), models.ToolResultStatusOK)
	wants(t, text, "# Potato\n", "It is a tuber.", "[One](https://example.org/a)", "[Language 9](https://example.org/9)")
	lacks(t, text, "¶", "javascript", "#tuber", "Title 1", "/empty")
	if strings.Index(text, "Language 0") < strings.Index(text, "[One]") {
		t.Errorf("the menu comes before the text:\n%s", text)
	}
}

// The title a page states goes to the Client as the result's Metadata, on one
// line and no longer than titleBytes, and the text the model is sent is the
// same as it was without: the address, the whole title, a blank line and the
// page. A page with no title, and a text, carry none.
func TestAPageStatesItsTitleToTheClient(t *testing.T) {
	long := strings.Repeat("é", titleBytes)
	for name, c := range map[string]struct {
		contentType, body, text, title string
	}{
		"a title": {"text/html", "<html><head><title> The  lease </title></head><body><main><h1>Notice</h1><p>Hello.</p></main></body></html>",
			"https://example.org/lease\nThe lease\n\n# Notice\n\nHello.", "The lease"},
		"a long title": {"text/html", "<html><head><title>" + long + "</title></head><body><p>Hello.</p></body></html>",
			"https://example.org/lease\n" + long + "\n\nHello.", long[:titleBytes]},
		"no title": {"text/html", "<html><body><p>Hello.</p></body></html>", "https://example.org/lease\n\nHello.", ""},
		"a text":   {"text/plain", "Hello.", "https://example.org/lease\n\nHello.", ""},
	} {
		r := newRig(t)
		r.serve(c.contentType, c.body)
		res, err := r.execute(context.Background(), contract.ToolWebFetch, page("https://example.org/lease"))
		if err != nil || len(res.Content) != 1 || res.Content[0].Text != c.text {
			t.Errorf("%s: the model is sent %+v (%v), want exactly %q", name, res.Content, err, c.text)
		}
		if got := res.Metadata[contract.MetaTitle]; got != c.title || (c.title == "") != (res.Metadata == nil) {
			t.Errorf("%s: metadata = %v, want the title %q alone", name, res.Metadata, c.title)
		}
	}
}

// Web works without Keep (diskless mode): long pages are
// truncated cleanly, non-text files report their type without saving, and
// oversized responses omit command hints.
func TestWebFetchThatKeepsNothing(t *testing.T) {
	r := &rig{t: t, hosts: map[string]http.HandlerFunc{}, keys: map[string]string{}}
	r.web = New(Config{Transport: r})
	for _, tool := range r.web.Tools() {
		if tool.Spec().ID == contract.ToolWebFetch && strings.Contains(tool.Spec().Description, "Scratchpad") {
			t.Errorf("diskless web_fetch description mentions Scratchpad: %q", tool.Spec().Description)
		}
	}

	var long strings.Builder
	for n := range 3000 {
		fmt.Fprintf(&long, "line %d\n", n+1)
	}
	r.serve("text/plain", long.String())
	text := r.call(contract.ToolWebFetch, page("https://example.org/long.txt"), models.ToolResultStatusOK)
	wants(t, text, "Full page not saved because no scratchpad is configured.")
	lacks(t, text, "Read on with read")

	r.serve("application/pdf", "%PDF-1.7 \x00\x01")
	pdf := r.call(contract.ToolWebFetch, page("https://example.org/doc.pdf"), models.ToolResultStatusOK)
	wants(t, pdf, "application/pdf", "not saved: no scratchpad configured")

	r.serve("text/plain", strings.Repeat("x", maxDownloadBytes+1))
	huge := r.call(contract.ToolWebFetch, page("https://example.org/huge.txt"), models.ToolResultStatusFailed)
	wants(t, huge, "larger than")
	lacks(t, huge, "download it with a command")
}

// The files are named as Keep says, such as below $GOTATO_SCRATCHPAD, for a long
// page and for a file.
func TestWebFetchNamesAFileAsKeepSays(t *testing.T) {
	r := &rig{t: t, hosts: map[string]http.HandlerFunc{}, keys: map[string]string{}}
	spilled := map[string][]byte{}
	r.web = New(Config{
		Transport: r,
		Keep: func(_ context.Context, _ models.SessionID, kind, ending string, content []byte) (contract.KeptFile, error) {
			name := kind + "-1" + ending
			spilled[name] = append([]byte(nil), content...)
			return contract.KeptFile{Ref: "$" + contract.ScratchpadEnv + "/" + name, CommandsOnly: true}, nil
		},
	})

	var long strings.Builder
	for n := range 3000 {
		fmt.Fprintf(&long, "line %d\n", n+1)
	}
	r.serve("text/plain", long.String())
	text := r.call(contract.ToolWebFetch, page("https://example.org/long.txt"), models.ToolResultStatusOK)
	wants(t, text, "Read on with bash, for example: tail -n +", " $"+contract.ScratchpadEnv+"/page-1.md]")
	if string(spilled["page-1.md"]) != long.String() {
		t.Fatalf("spilled page mismatch: len=%d", len(spilled["page-1.md"]))
	}

	r.serve("application/pdf", "%PDF-1.7 \x00\x01")
	pdf := r.call(contract.ToolWebFetch, page("https://example.org/a.pdf"), models.ToolResultStatusOK)
	wants(t, pdf, "saved as $"+contract.ScratchpadEnv+"/file-1.pdf")
	if string(spilled["file-1.pdf"]) != "%PDF-1.7 \x00\x01" {
		t.Fatalf("spilled pdf mismatch: %q", spilled["file-1.pdf"])
	}
}

// A file is saved under an ending the other tools know: the address's own when
// it is one of the type that the site states, or the type says nothing, and else
// the usual one of the type.
func TestAFileIsNamedForItsType(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct{ address, kind, want string }{
		{"https://example.org/photo", "image/jpeg", "file-1.jpg"},
		{"https://example.org/photo.JPEG", "image/jpeg", "file-1.JPEG"},
		{"https://example.org/a.b-c", "image/png", "file-1.png"},
		{"https://example.org/pdf/2301.12345", "application/pdf", "file-1.pdf"},
		{"https://example.org/get.php", "application/pdf", "file-1.pdf"},
		{"https://example.org/model.gguf", "application/octet-stream", "file-1.gguf"},
		{"https://example.org/table.parquet", "application/x-gotato-unknown", "file-1.parquet"},
	} {
		r.serve(c.kind, "\x00\x01")
		text := r.call(contract.ToolWebFetch, page(c.address), models.ToolResultStatusOK)
		if !strings.HasSuffix(text, "/"+c.want) {
			t.Errorf("%s of %s is saved as %q, want %s", c.address, c.kind, text, c.want)
		}
	}
}

// A list with much text of its own beside its links stays where it is, however
// many words its links have.
func TestAListWithTextOfItsOwnStays(t *testing.T) {
	r := newRig(t)
	var list strings.Builder
	for range 12 {
		// 60 letters linked and 55 not; the spaces between the words of a link are no text.
		list.WriteString(`<li><a href="/x">` + strings.TrimSpace(strings.Repeat("a ", 60)) + `</a> ` + strings.Repeat("b", 55) + "</li>")
	}
	r.serve("text/html", "<html><body><main><ul>"+list.String()+"</ul><p>"+strings.Repeat("After. ", 60)+"</p></main></body></html>")
	text := r.call(contract.ToolWebFetch, page("https://example.org/list"), models.ToolResultStatusOK)
	if strings.Index(text, "bbb") > strings.Index(text, "After.") {
		t.Errorf("the list was moved behind the text after it:\n%.300s", text)
	}
}
