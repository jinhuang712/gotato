package harness

import (
	"context"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// The bounds of what a search answers.
const (
	// matchesListed is the most places of one Session a search lists.
	matchesListed = 3
	// sentenceRunes is the most of a sentence a match shows, and leadRunes
	// how much of it stands before the text found when it is cut.
	sentenceRunes = 140
	leadRunes     = 40
)

// searchCache is what searches read of the Sessions: the text of each, kept
// until the Session is updated. It holds the Sessions of the last search
// alone, so it holds no more than the list does.
type searchCache struct {
	// mu is held through a search, so that two searches read a Session once.
	mu    sync.Mutex
	texts map[string]sessionText
}

// sessionText is what the person and the Agent said in a Session, as of the
// time the Session was updated.
type sessionText struct {
	updated time.Time
	items   []itemText
}

// itemText is the text of a message of the person or a reply, by the ID the
// timeline gives it, and who said it.
type itemText struct {
	id, by, text string
}

// errSaidBy answers a search for a text said by someone other than the
// person or the Agent.
var errSaidBy = models.ErrorOf(models.CodeInvalidArgument, "harness: a search finds what the person or the Agent said")

// search answers GET RouteSearch.
func (h *Harness) search(w http.ResponseWriter, r *http.Request) {
	q := contract.SearchQuery{Text: strings.TrimSpace(r.URL.Query().Get("q")), By: r.URL.Query().Get("by")}
	if q.By != "" && q.By != contract.SaidByPerson && q.By != contract.SaidByAgent {
		writeError(w, errSaidBy)
		return
	}
	result := contract.SearchResult{Sessions: []contract.SessionFound{}}
	if q.Text == "" {
		writeJSON(w, http.StatusOK, result)
		return
	}
	infos, err := h.newest(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	texts := h.found.read(r.Context(), infos, h.textOf)
	if r.Context().Err() != nil {
		return
	}
	for _, info := range infos {
		found := texts[info.ID].find(q)
		found.Session = h.infoOf(info, h.remember(info.ID, factsOf(info.Metadata, info.Runs)))
		if found.Count > 0 || q.By == "" && titleHolds(found.Session.Title, q.Text) {
			result.Sessions = append(result.Sessions, found)
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// read returns the text of each Session of infos, read with textOf where the
// cache holds none or an older one, and keeps those alone. A Session whose
// text cannot be read is left out.
func (c *searchCache) read(ctx context.Context, infos []record.Info, textOf func(context.Context, record.Info) (sessionText, error)) map[string]sessionText {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make(map[string]sessionText, len(infos))
	for _, info := range infos {
		held, ok := c.texts[info.ID]
		if !ok || !held.updated.Equal(info.UpdatedAt) {
			var err error
			if held, err = textOf(ctx, info); err != nil {
				// [LIMITATION] a Session that cannot be read now, such as one deleted since the list, is left out, and hides no other.
				continue
			}
		}
		kept[info.ID] = held
	}
	if ctx.Err() != nil {
		// [LIVENESS] a search the Client gave up on keeps what it read, and forgets nothing it did not reach.
		merged := maps.Clone(c.texts)
		maps.Copy(merged, kept)
		c.texts = merged
		return kept
	}
	c.texts = kept
	return kept
}

// textOf reads what the person and the Agent said in a Session from its
// stored Events, folded as a Client folds them, so that a search finds what
// the conversation shows and the item IDs a Client gives.
func (h *Harness) textOf(ctx context.Context, info record.Info) (sessionText, error) {
	events, err := h.runner.Events(ctx, info.ID)
	if err != nil {
		return sessionText{}, err
	}
	state := timeline.New()
	for _, e := range events {
		state.Apply(e)
	}
	held := sessionText{updated: info.UpdatedAt}
	for _, it := range state.Items() {
		text, by := "", contract.SaidByAgent
		switch it.Kind {
		case timeline.ItemUser:
			text, by = contract.PlainMarks(it.Text, it.Files), contract.SaidByPerson
		case timeline.ItemReply:
			text = it.Text
		}
		if strings.TrimSpace(text) != "" {
			held.items = append(held.items, itemText{id: it.ID, by: by, text: text})
		}
	}
	return held, nil
}

// find counts the times the Session's text holds the text of q, in what
// the one q names said, and lists the first items that do with the sentence
// of their first match.
func (s sessionText) find(q contract.SearchQuery) contract.SessionFound {
	var found contract.SessionFound
	needle := strings.ToLower(q.Text)
	for _, it := range s.items {
		if q.By != "" && it.by != q.By {
			continue
		}
		lower := strings.ToLower(it.text)
		n := strings.Count(lower, needle)
		if n == 0 {
			continue
		}
		found.Count += n
		if len(found.Matches) < matchesListed {
			at, length := matchAt(it.text, lower, needle)
			found.Matches = append(found.Matches, contract.Match{Item: it.id, By: it.by, Text: sentenceAround(it.text, at, length)})
		}
	}
	return found
}

// titleHolds says title holds text, with no regard to case.
func titleHolds(title, text string) bool {
	return strings.Contains(strings.ToLower(title), strings.ToLower(text))
}

// matchAt is where the first match of needle in lower, the text in lower
// case, stands in text, and how many bytes long it is there. Lower case
// changes the bytes of some letters but never their number, so the match is
// found again by counting letters.
func matchAt(text, lower, needle string) (at, length int) {
	i := strings.Index(lower, needle)
	start := byteOfRune(text, utf8.RuneCountInString(lower[:i]))
	end := byteOfRune(text, utf8.RuneCountInString(lower[:i+len(needle)]))
	return start, end - start
}

// byteOfRune is the byte where the n-th letter of text starts.
func byteOfRune(text string, n int) int {
	for i := range text {
		if n == 0 {
			return i
		}
		n--
	}
	return len(text)
}

// sentenceAround is the sentence of text that holds the length bytes at at:
// from the end of the sentence or line before it to the end of its own, as
// one line with no Markdown marks at its start, and cut around the match
// with an ellipsis when it is longer than sentenceRunes.
func sentenceAround(text string, at, length int) string {
	start, end := sentenceStart(text, at), sentenceEnd(text, at+length)
	runes := []rune(text[start:end])
	match := utf8.RuneCountInString(text[start:at])
	if len(runes) > sentenceRunes {
		from := max(0, match-leadRunes)
		to := min(len(runes), from+sentenceRunes)
		cut := string(runes[from:to])
		if from > 0 {
			cut = "…" + cut
		}
		if to < len(runes) {
			cut += "…"
		}
		return plainLine(cut)
	}
	return plainLine(string(runes))
}

// sentenceStart is where the sentence that holds the byte at starts.
func sentenceStart(text string, at int) int {
	for i := at; i > 0; {
		r, size := utf8.DecodeLastRuneInString(text[:i])
		if r == '\n' || endsSentence(r, text[i:]) {
			return i
		}
		i -= size
	}
	return 0
}

// sentenceEnd is where the sentence that goes on at the byte from ends,
// after its last mark.
func sentenceEnd(text string, from int) int {
	for i := from; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == '\n' {
			return i
		}
		i += size
		if endsSentence(r, text[i:]) {
			return i
		}
	}
	return len(text)
}

// endsSentence says r ends a sentence that rest follows: a full stop of
// Chinese or Japanese, a question or an exclamation mark, or a period that
// a space or the end follows, which a period in a name or a number does not.
func endsSentence(r rune, rest string) bool {
	switch r {
	case '。', '！', '？', '!', '?':
		return true
	case '.':
		next, _ := utf8.DecodeRuneInString(rest)
		return rest == "" || unicode.IsSpace(next)
	}
	return false
}

// plainLine is text as one line of plain words: its spaces and lines as
// single spaces, with no mark of a heading, a quote or a list at its start,
// and no mark of emphasis or code.
func plainLine(text string) string {
	text = strings.NewReplacer("**", "", "__", "", "`", "").Replace(text)
	text = strings.TrimLeft(strings.Join(strings.Fields(text), " "), "#> ")
	for _, mark := range []string{"- ", "* ", "+ "} {
		text = strings.TrimPrefix(text, mark)
	}
	return text
}
