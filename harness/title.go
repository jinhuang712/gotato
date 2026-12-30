package harness

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

const (
	// titleRunes is the most characters of a prompt a title takes.
	titleRunes = 60
	// titleMore follows a title that left part of its line out.
	titleMore = "…"
	// forkTitle follows the title of a forked Session, so the list tells it from
	// the one it was forked from.
	forkTitle = " (fork)"
)

// rename answers POST RouteTitle: it shows and stores the person's title,
// including during a Run.
func (h *Harness) rename(w http.ResponseWriter, r *http.Request) {
	var request contract.Rename
	if !DecodeJSON(w, r, &request) {
		return
	}
	id, title := r.PathValue("id"), strings.TrimSpace(request.Title)
	if title == "" {
		WriteError(w, models.ErrorOf(models.CodeInvalidArgument, "the title is blank"))
		return
	}
	h.settle(r.Context(), id)
	if _, err := h.factsNow(r.Context(), id); err != nil {
		WriteError(w, err)
		return
	}
	if err := h.applyPersonTitle(id, title); err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeSessions)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Harness) applyPersonTitle(id, title string) error {
	defer h.storing.Lock(id)()
	return h.change(id, map[string]string{
		contract.SessionTitle:   title,
		contract.SessionTitleBy: contract.TitleByPerson,
	})
}

// seeTitle reads a reply or a Tool Result of the watch for a title the Agent
// reported, and reports it.
func (h *Harness) seeTitle(id string, message models.Message) {
	if h.titles == nil {
		h.titles = map[string]titleCalls{}
	}
	if h.titles[id] == nil {
		h.titles[id] = titleCalls{}
	}
	if title, ok := h.titles[id].see(message); ok {
		h.titleReported(id, title)
	}
}

// titleCalls holds, by call, the titles the update_session calls of one
// Session name, until each call's result says whether the tool accepted it.
type titleCalls map[models.ToolCallID]string

// see reads one Message of the Session, a reply or a Tool Result, in order,
// and returns the title of an update_session call once its result says the
// tool accepted it.
func (c titleCalls) see(message models.Message) (string, bool) {
	for _, call := range message.ToolCalls {
		if call.ToolID != contract.ToolUpdateSession {
			continue
		}
		var update contract.SessionUpdate
		if json.Unmarshal(call.Arguments, &update) == nil && update.Title != "" {
			c[call.ID] = update.Title
		}
	}
	result := message.ToolResult
	if result == nil {
		return "", false
	}
	title, ok := c[result.CallID]
	delete(c, result.CallID)
	// [CONTRACT] a title is taken only once update_session accepted the report.
	return title, ok && result.Status == models.ToolResultStatusOK
}

// titleBehind returns the last title the Agent reported in the Messages of doc,
// when doc stores another and the person gave none.
func titleBehind(doc record.Document) (string, bool) {
	if doc.Metadata[contract.SessionTitleBy] == contract.TitleByPerson {
		return "", false
	}
	calls, last := titleCalls{}, ""
	for _, message := range doc.Messages {
		if title, ok := calls.see(message); ok {
			last = title
		}
	}
	return last, last != "" && last != doc.Metadata[contract.SessionTitle]
}

// titleReported shows and schedules a write of the Agent's title, unless the person
// gave the title.
func (h *Harness) titleReported(id, title string) {
	f, held := h.sessions.factsOf(id)
	if !held || f.byPerson {
		return
	}
	h.sessions.note(id, map[string]string{contract.SessionTitle: title})
	h.hub.send(contract.NoticeSessions)
	// [LIVENESS] the watch keeps reading while the title waits for the Writer.
	h.letters.Go(func() { h.keep(id, nil) })
}

// titleUpdate is the title a Run writes into the metadata first: the one the
// Agent reported, or the first line of the first prompt when the Session has
// none. It is empty, and never nil, when there is none to write.
func (h *Harness) titleUpdate(id string, message wording.Said) map[string]string {
	out := map[string]string{}
	f, ok := h.sessions.factsOf(id)
	if !ok {
		return out
	}
	if title, waits := f.unstored[contract.SessionTitle]; waits {
		out[contract.SessionTitle] = title
	} else if f.title == "" {
		out[contract.SessionTitle] = titleOf(message)
	}
	return out
}

// titleOf is the title a message gives. A file is named in it as a person reads its
// mark, such as "Image 1".
func titleOf(message wording.Said) string {
	return titleFrom(contract.PlainMarks(message.Words, message.Files))
}

// titleFrom is the title that text gives: its first line that holds anything, cut
// between two words to fit titleRunes, or at titleRunes when no space fits, with
// titleMore after it when anything was left out.
func titleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	runes := []rune(line)
	if len(runes) <= titleRunes {
		return line
	}
	kept := string(runes[:titleRunes])
	if unicode.IsSpace(runes[titleRunes]) {
		return kept + titleMore
	}
	if i := strings.LastIndexFunc(kept, unicode.IsSpace); i > 0 {
		kept = strings.TrimRightFunc(kept[:i], unicode.IsSpace)
	}
	return kept + titleMore
}

// retitle gives the Session the first line of now for its title when its
// title is still the first line of before, the message now takes the place
// of. A title the person gave or the Agent reported stays.
func (h *Harness) retitle(id string, before, now wording.Said) {
	was, title := titleOf(before), titleOf(now)
	if f, _ := h.sessions.factsOf(id); !f.byPerson && f.title == was {
		h.sessions.note(id, map[string]string{contract.SessionTitle: title})
	}
}

// nameAfter gives the Session the first line of a message for its title, unless
// the person gave it one.
func (h *Harness) nameAfter(id string, message wording.Said) {
	h.sessions.note(id, map[string]string{contract.SessionTitle: titleOf(message)})
}
