package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// maxAnswerBytes is the most of a service's answer that is read.
	maxAnswerBytes = 1 << 20
	// commandBytes is the most of a command's output a search returns.
	commandBytes = maxPages * excerptBytes
	// commandWait is how long a command that was ended may hold its output
	// open.
	commandWait = 2 * time.Second
	// queryEnv names the variable a command finds the query in.
	queryEnv = "QUERY"
)

// service is a search service: one that ships, reached by a call of a tool
// of its MCP server, or a command of the person's own.
type service struct {
	name string
	// command is the person's own, and the rest is of a service that ships.
	command string

	url, tool string
	arguments func(query string) any
	pages     func(text string) []found
	// variable holds the person's key, which is sent in header after prefix.
	variable, header, prefix string
}

// shipped are the services a search asks when the person names none, in this
// order. Each answers with no key, up to a free limit it does not publish.
// Exa comes second, since its policy lets it train on the queries.
var shipped = []service{
	{
		name: "parallel", url: "https://mcp.parallel.ai/mcp", tool: "web_search",
		arguments: func(query string) any {
			return map[string]any{"objective": query, "search_queries": []string{query}}
		},
		pages:    parallelPages,
		variable: "PARALLEL_API_KEY", header: "Authorization", prefix: "Bearer ",
	},
	{
		name: "exa", url: "https://mcp.exa.ai/mcp", tool: "web_search_exa",
		arguments: func(query string) any { return map[string]any{"query": query, "numResults": maxPages} },
		pages:     exaPages,
		variable:  "EXA_API_KEY", header: "X-Api-Key",
	},
}

// settings is what the person states in contract.WebFile.
type settings struct {
	// Search are the services to ask, in order. Left out, it is those that
	// ship; empty, the search is off.
	Search *[]entry `json:"search"`
}

// entry names a service that ships, or with Command one of the person's own:
// a shell command that finds the query in $QUERY and prints what it found.
type entry struct {
	Name    string `json:"name"`
	Command string `json:"command,omitempty"`
}

// file is the path of the person's web file.
func (w *Web) file() string { return filepath.Join(w.cfg.Dir, contract.WebFile) }

// Problem is what is wrong with the person's web file, or "".
func (w *Web) Problem() string {
	if _, err := w.services(); err != nil {
		return err.Error()
	}
	return ""
}

// services are the services to ask, in order, as the person's file stands.
func (w *Web) services() ([]service, error) {
	if w.cfg.Dir == "" {
		return shipped, nil
	}
	raw, err := os.ReadFile(w.file())
	if errors.Is(err, fs.ErrNotExist) {
		return shipped, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", w.file(), err)
	}
	var s settings
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&s); err != nil {
		return nil, fmt.Errorf("read %s: %w", w.file(), err)
	}
	if s.Search == nil {
		return shipped, nil
	}
	services := make([]service, 0, len(*s.Search))
	for _, e := range *s.Search {
		named, err := e.service()
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", w.file(), err)
		}
		services = append(services, named)
	}
	return services, nil
}

// service is the service the entry names.
func (e entry) service() (service, error) {
	if e.Name == "" {
		return service{}, errors.New("a search service has no name")
	}
	if e.Command != "" {
		return service{name: e.Name, command: e.Command}, nil
	}
	for _, s := range shipped {
		if s.name == e.Name {
			return s, nil
		}
	}
	return service{}, fmt.Errorf("the search service %s has no command, and none of that name ships", e.Name)
}

// runCommand runs a service of the person's own and returns what it printed.
func runCommand(ctx context.Context, command, query string) (string, error) {
	// [SECURITY] the query reaches the command as a variable, never as a part of its text, so it runs nothing.
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env = append(os.Environ(), queryEnv+"="+query)
	// [LIVENESS] a process the command left behind does not hold the search past commandWait.
	cmd.WaitDelay = commandWait
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", reason(err.Error()+" "+stderr.String(), "")
	}
	printed := strings.TrimSpace(stdout.String())
	if printed == "" {
		return "", errors.New("it printed nothing")
	}
	return cut(printed, commandBytes), nil
}

// callMCP calls the search tool of a service that ships and returns the text
// of its result. One request does it: these servers need no handshake.
func (w *Web) callMCP(ctx context.Context, s service, key, query string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": s.tool, "arguments": s.arguments(query)},
	})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("User-Agent", userAgent)
	if key != "" {
		request.Header.Set(s.header, s.prefix+key)
	}
	response, err := w.client.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s %s", response.Status, answer)
	}
	return toolText(answer)
}

// message is a JSON-RPC message of an MCP server, as far as a tool call's
// answer needs it.
type message struct {
	Result *toolResult `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// toolResult is the result of an MCP server's tool.
type toolResult struct {
	IsError bool `json:"isError"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// text is what the tool answered, or the error it answered with.
func (r toolResult) text() (string, error) {
	var text strings.Builder
	for _, part := range r.Content {
		text.WriteString(part.Text)
	}
	if r.IsError {
		return "", errors.New(text.String())
	}
	return text.String(), nil
}

// toolText is the text of the tool result in an answer, which is the message
// itself or a stream of events that holds it among others.
func toolText(answer []byte) (string, error) {
	for line := range bytes.Lines(answer) {
		line = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		var m message
		if !bytes.HasPrefix(line, []byte("{")) || json.Unmarshal(line, &m) != nil {
			continue
		}
		if m.Error != nil {
			return "", errors.New(m.Error.Message)
		}
		if m.Result != nil {
			return m.Result.text()
		}
	}
	return "", errors.New("its answer holds no result")
}

// parallelPages reads the JSON Parallel answers with.
func parallelPages(text string) []found {
	var answer struct {
		Results []struct {
			URL       string   `json:"url"`
			Title     string   `json:"title"`
			Published string   `json:"publish_date"`
			Excerpts  []string `json:"excerpts"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(text), &answer) != nil {
		return nil
	}
	pages := make([]found, len(answer.Results))
	for i, r := range answer.Results {
		pages[i] = found{title: oneLine(r.Title), url: r.URL, published: day(r.Published), excerpt: strings.TrimSpace(strings.Join(r.Excerpts, "\n\n"))}
	}
	return pages
}

// exaPages reads the blocks of text Exa answers with.
func exaPages(text string) []found {
	var pages []found
	for block := range strings.SplitSeq(text, "\n\n---\n\n") {
		head, excerpt, _ := strings.Cut(block, "\nHighlights:")
		var p found
		for line := range strings.Lines(head) {
			name, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			if value == "N/A" {
				continue
			}
			switch name {
			case "Title":
				p.title = oneLine(value)
			case "URL":
				p.url = value
			case "Published":
				p.published = day(value)
			}
		}
		if p.url != "" {
			p.excerpt = strings.TrimSpace(excerpt)
			pages = append(pages, p)
		}
	}
	return pages
}

// day is the date of a time, whose hour says nothing of a page.
func day(published string) string {
	return published[:min(len(published), len(time.DateOnly))]
}

// oneLine is text with each run of white space as one space.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
