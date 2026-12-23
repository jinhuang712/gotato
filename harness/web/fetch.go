package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// The bounds of a fetch.
const (
	// pageBytes is the most of a page's text a result holds. It is half the
	// default page of a ReadBack, past which the runtime would move the result
	// out of the Context and keep only its start.
	pageBytes = 16 * 1024
	// maxDownloadMB is the largest file that is fetched, and maxDownloadBytes
	// the same in bytes.
	maxDownloadMB    = 20
	maxDownloadBytes = maxDownloadMB << 20
	// titleBytes is the most of a page's title the result's Metadata holds.
	titleBytes = 200
	// fetchTimeout bounds a fetch.
	fetchTimeout = 60 * time.Second
	// sniffBytes is how much of a file tells its type.
	sniffBytes = 512
	// accept asks a site that has its page as Markdown for that.
	accept = "text/markdown, text/html;q=0.9, text/plain;q=0.8, */*;q=0.5"
)

// fetchTool is web_fetch.
type fetchTool struct{ w *Web }

// Spec implements models.Tool.
func (t fetchTool) Spec() models.ToolSpec {
	spec := fetchSpec
	if t.w.cfg.Keep == nil {
		spec.Description = fetchKeepsNothingDescription
	}
	return spec
}

// Execute implements models.Tool.
func (t fetchTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var args contract.WebFetchArgs
	if failure := tool.Decode(use, &args); failure != "" {
		return tool.Failed(failure, nil), nil
	}
	text, title, err := t.w.read(ctx, use.SessionID, args.URL)
	if ctx.Err() != nil {
		return models.ToolResult{}, ctx.Err()
	}
	if err != nil {
		return tool.Failed("Cannot read "+args.URL+": "+err.Error()+".", nil), nil
	}
	res := tool.OK(text, nil)
	if title != "" {
		// The title goes to the Client only: the text the model is sent is the same.
		res.Metadata = map[string]string{contract.MetaTitle: cut(title, titleBytes)}
	}
	return res, nil
}

// read fetches an address and returns what the model is told of it, then the
// title of the page when it states one.
func (w *Web) read(ctx context.Context, session models.SessionID, address string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	target, err := addressOf(address)
	if err != nil {
		return "", "", err
	}
	d, err := w.download(ctx, target)
	if err != nil {
		return "", "", err
	}
	if !d.isText() {
		if w.cfg.Keep == nil {
			return fmt.Sprintf("%s\nIt is no text but a file of %s, %d bytes (not saved: no scratchpad configured).", d.url, d.kind, len(d.body)), "", nil
		}
		file, err := w.cfg.Keep(ctx, session, "file", d.extension(), d.body)
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf("%s\nIt is no text but a file of %s, %d bytes, saved as %s", d.url, d.kind, len(d.body), file), "", nil
	}
	title, text, err := d.text()
	if err != nil {
		return "", "", err
	}
	text, err = w.fit(ctx, session, text)
	if err != nil {
		return "", "", err
	}
	line := title
	if line != "" {
		line += "\n"
	}
	return d.url.String() + "\n" + line + "\n" + text, title, nil
}

// addressOf reads an address as a person writes it, with https when it names
// no scheme.
func addressOf(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	target, err := url.Parse(address)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return nil, errors.New("it is not an http or https address")
	}
	return target, nil
}

// download is what an address answered.
type download struct {
	// url is where the answer came from, after any redirect.
	url *url.URL
	// kind is the media type, and header the whole Content-Type.
	kind, header string
	body         []byte
	// ok says the site gave what was asked for.
	ok bool
}

// download fetches target, following its redirects.
func (w *Web) download(ctx context.Context, target *url.URL) (download, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), http.NoBody)
	if err != nil {
		return download{}, err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept", accept)
	response, err := w.client.Do(request)
	if err != nil {
		return download{}, err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxDownloadBytes+1))
	if err != nil {
		return download{}, err
	}
	// [LIVENESS] an endless answer would fill the memory every Session shares.
	if len(body) > maxDownloadBytes {
		if w.cfg.Keep == nil {
			return download{}, fmt.Errorf("it is larger than %d MB", maxDownloadMB)
		}
		return download{}, fmt.Errorf("it is larger than %d MB; download it with a command", maxDownloadMB)
	}
	d := download{url: response.Request.URL, header: response.Header.Get("Content-Type"), body: body, ok: response.StatusCode/100 == 2}
	if d.kind, _, _ = mime.ParseMediaType(d.header); d.kind == "" {
		d.header = http.DetectContentType(body[:min(len(body), sniffBytes)])
		d.kind, _, _ = mime.ParseMediaType(d.header)
	}
	if !d.ok {
		return download{}, fmt.Errorf("the site answered %s%s", response.Status, d.words())
	}
	return d, nil
}

// words is the start of what a site said when it refused, for the model.
func (d download) words() string {
	if !d.isText() {
		return ""
	}
	_, text, err := d.text()
	if text = oneLine(text); err != nil || text == "" {
		return ""
	}
	return ": " + cut(text, reasonBytes)
}

// isText reports whether the answer is a page or another text.
func (d download) isText() bool {
	if strings.HasPrefix(d.kind, "text/") || strings.HasSuffix(d.kind, "+json") || strings.HasSuffix(d.kind, "+xml") && d.kind != "image/svg+xml" {
		return true
	}
	switch d.kind {
	case "application/json", "application/xml", "application/javascript", "application/yaml", "application/x-yaml", "application/toml", "application/x-ndjson", "application/x-sh":
		return true
	}
	return false
}

// isPage reports whether the answer is HTML.
func (d download) isPage() bool { return d.kind == "text/html" || d.kind == "application/xhtml+xml" }

// text is the title of a page and its text as Markdown, or any other text as
// it is.
func (d download) text() (title, text string, err error) {
	if d.isPage() {
		return markdown(d)
	}
	text, err = d.decoded()
	return "", text, err
}

// ownEnding is an ending of an address that says the type of its file.
var ownEnding = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)

// usualEndings are the endings of the types whose usual one is not the first
// that the system lists, which it does by the alphabet.
var usualEndings = map[string]string{"image/jpeg": ".jpg", "audio/mpeg": ".mp3", "video/mp4": ".mp4"}

// extension is the end of a file's name that says its type to the other
// tools: the address's own, else the usual one of the media type.
func (d download) extension() string {
	if own := path.Ext(d.url.Path); ownEnding.MatchString(own) {
		return own
	}
	if usual, ok := usualEndings[d.kind]; ok {
		return usual
	}
	if known, _ := mime.ExtensionsByType(d.kind); len(known) > 0 && ownEnding.MatchString(known[0]) {
		return known[0]
	}
	return ""
}

// fit returns text whole within pageBytes, and else its first lines with a
// line that says how to read on in the file that holds all of it (or notes
// that the rest was not saved when nothing is kept).
func (w *Web) fit(ctx context.Context, session models.SessionID, text string) (string, error) {
	if len(text) <= pageBytes {
		return text, nil
	}
	start := cut(text, pageBytes)
	if end := strings.LastIndexByte(start, '\n'); end > 0 {
		start = start[:end+1]
	} else {
		start += "\n"
	}
	if w.cfg.Keep == nil {
		return start + fmt.Sprintf("[Cut here: %d of %d characters. Full page not saved because no scratchpad is configured.]",
			utf8.RuneCountInString(start), utf8.RuneCountInString(text)), nil
	}
	file, err := w.cfg.Keep(ctx, session, "page", ".md", []byte(text))
	if err != nil {
		return "", err
	}
	next := strings.Count(start, "\n") + 1
	if !strings.HasPrefix(text, start) {
		// The cut fell inside the first line, which is read again.
		next = 1
	}
	return start + fmt.Sprintf("[Cut here: %d of %d characters. Read on with read, offset=%d, path %s]",
		utf8.RuneCountInString(start), utf8.RuneCountInString(text), next, file), nil
}
