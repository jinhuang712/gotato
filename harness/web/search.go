package web

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The bounds of a search.
const (
	// maxPages is the most pages a search returns.
	maxPages = 8
	// excerptBytes is the most of one page's excerpt a search returns.
	excerptBytes = 1500
	// searchTimeout bounds how long one service may take to answer.
	searchTimeout = 25 * time.Second
	// reasonBytes is the most of a service's own words a result gives as the
	// reason it did not answer.
	reasonBytes = 300
)

// found is one page a search found.
type found struct{ title, url, published, excerpt string }

// searchTool is web_search.
type searchTool struct{ w *Web }

// Spec implements models.Tool.
func (t searchTool) Spec() models.ToolSpec { return t.w.search }

// Execute implements models.Tool. It asks the services in their order until
// one answers.
func (t searchTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var args contract.WebSearchArgs
	if failure := decode(use, &args); failure != "" {
		return result(models.ToolResultStatusFailed, failure), nil
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return result(models.ToolResultStatusFailed, "The query is blank."), nil
	}
	services, err := t.w.services()
	if err != nil {
		// [SECURITY] a file that cannot be read sends the query nowhere: the person may have named their own service to keep it from the others.
		return result(models.ToolResultStatusFailed, "The search is not set up: "+err.Error()+"."), nil
	}
	if len(services) == 0 {
		return result(models.ToolResultStatusFailed, "The person turned the search off in "+t.w.file()+"."), nil
	}
	var refused []string
	for _, s := range services {
		text, err := t.w.ask(ctx, s, query)
		if ctx.Err() != nil {
			return models.ToolResult{}, ctx.Err()
		}
		if err == nil {
			return result(models.ToolResultStatusOK, heading(s, refused)+text), nil
		}
		refused = append(refused, s.name+" did not answer: "+err.Error())
	}
	return result(models.ToolResultStatusFailed, t.w.noAnswer(services, refused)), nil
}

// ask puts the query to one service, within searchTimeout.
func (w *Web) ask(ctx context.Context, s service, query string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	if s.command != "" {
		return runCommand(ctx, s.command, query)
	}
	key := w.cfg.Key(s.variable)
	text, err := w.callMCP(ctx, s, key, query)
	if err != nil {
		return "", reason(err.Error(), key)
	}
	pages := s.pages(text)
	if len(pages) == 0 {
		// [FAILURE-CLASS] a service may say in a plain text that its free limit is reached, so a text that names no page is no answer.
		return "", reason(text, key)
	}
	return render(pages), nil
}

// reason is an error of a service's own words, in short and on one line.
func reason(words, key string) error {
	if key != "" {
		// [SECURITY] a service may repeat the key it refuses, and the result goes into the Record.
		words = strings.ReplaceAll(words, key, "…")
	}
	return fmt.Errorf("%s", cut(strings.Join(strings.Fields(words), " "), reasonBytes))
}

// heading is the first lines of a result: the day, which a model cannot know
// otherwise, the service that answered and those that did not.
func heading(s service, refused []string) string {
	lines := []string{fmt.Sprintf("Searched on %s with %s.", time.Now().Format(time.DateOnly), s.name)}
	return strings.Join(append(lines, refused...), "\n") + "\n\n"
}

// noAnswer is the text of a search that no service answered.
func (w *Web) noAnswer(services []service, refused []string) string {
	lines := append([]string{"No search service answered."}, refused...)
	var variables []string
	for _, s := range services {
		if s.variable != "" && w.cfg.Key(s.variable) == "" {
			variables = append(variables, s.variable)
		}
	}
	if len(variables) > 0 {
		lines = append(lines, "A key of the person's raises a free limit: "+strings.Join(variables, " or ")+" in "+filepath.Join(w.cfg.Dir, contract.KeyFile)+".")
	}
	return strings.Join(append(lines, "Which services are asked is set in "+w.file()+"."), "\n")
}

// render writes the pages as the model reads them.
func render(pages []found) string {
	var b strings.Builder
	for i, p := range pages[:min(len(pages), maxPages)] {
		if i > 0 {
			b.WriteString("\n\n")
		}
		title := p.title
		if title == "" {
			title = p.url
		}
		b.WriteString("## " + title)
		if title != p.url {
			b.WriteString("\n" + p.url)
		}
		if p.published != "" {
			b.WriteString("\nPublished: " + p.published)
		}
		b.WriteString("\n")
		if p.excerpt != "" {
			b.WriteString("\n" + cut(p.excerpt, excerptBytes))
		}
	}
	return b.String()
}
