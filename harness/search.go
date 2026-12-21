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
	if q.Text == "" {
		writeJSON(w, http.StatusOK, contract.SearchResult{Sessions: []contract.SessionFound{}})
		return
	}
	result, err := h.runSearch(r.Context(), q)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, err)
		return
	}
	if result.Sessions == nil {
		result.Sessions = []contract.SessionFound{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Harness) runSearch(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error) {
	if h.cfg.Search != nil {
		return h.cfg.Search(ctx, q)
	}
	infos, err := h.newest(ctx)
	if err != nil {
		return contract.SearchResult{}, err
	}
	texts := h.found.read(ctx, infos, h.textOf)
	if ctx.Err() != nil {
		return contract.SearchResult{}, ctx.Err()
	}
	result := contract.SearchResult{Sessions: []contract.SessionFound{}}
	for _, info := range infos {
		if ctx.Err() != nil {
			return contract.SearchResult{}, ctx.Err()
		}
		f := h.viewFacts(info.ID, factsOf(info.Metadata, info.Runs, info.CreatedAt))
		session := h.sessionInfo(ctx, info, f, nil)
		if found, ok := texts[info.ID].find(q, session.Title); ok {
			found.Session = session
			result.Sessions = append(result.Sessions, found)
		}
	}
	return result, nil
}

// read returns the text of each Session of infos, read with textOf where the
// cache holds none or an older one, and keeps those alone. A Session whose
// text cannot be read is left out.
func (c *searchCache) read(ctx context.Context, infos []record.Info, textOf func(context.Context, record.Info) (sessionText, error)) map[string]sessionText {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := make(map[string]sessionText, len(infos))
	for _, info := range infos {
		if ctx.Err() != nil {
			break
		}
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
		merged := make(map[string]sessionText, len(c.texts)+len(kept))
		maps.Copy(merged, c.texts)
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

// find counts the times the Session's text holds a word of q, in what the
// one q names said, and lists the first items that do, each with its
// sentence that holds the most of the words. It says whether the text holds
// every word, with the title too when q names no one.
func (s sessionText) find(q contract.SearchQuery, title string) (contract.SessionFound, bool) {
	var found contract.SessionFound
	words := contract.SearchWords(q.Text)
	held := map[string]bool{}
	if q.By == "" {
		countWords(held, strings.ToLower(title), words)
	}
	for _, it := range s.items {
		if q.By != "" && it.by != q.By {
			continue
		}
		lower := strings.ToLower(it.text)
		n := countWords(held, lower, words)
		if n == 0 {
			continue
		}
		found.Count += n
		if len(found.Matches) < matchesListed {
			found.Matches = append(found.Matches, contract.Match{Item: it.id, By: it.by, Text: bestSentence(it.text, words)})
		}
	}
	return found, len(words) > 0 && len(held) == len(words)
}

// countWords counts the times lower holds each of words, and adds those it holds
// to held.
func countWords(held map[string]bool, lower string, words []string) int {
	n := 0
	for _, w := range words {
		if c := strings.Count(lower, w); c > 0 {
			held[w] = true
			n += c
		}
	}
	return n
}

// bestSentence is the sentence of text that holds the most distinct words of
// words, the first of those that hold as many, cut around its earliest match.
// Runs in linear time in len(text) without quadratic rune/boundary rescans.
func bestSentence(text string, words []string) string {
	var bestSent, bestLower string
	bestWords, bestIdx := 0, 0
	for start := 0; start < len(text); {
		end := sentenceEnd(text, start)
		sent := text[start:end]
		lower := strings.ToLower(sent)
		if n, idx := sentenceMatch(lower, words); n > bestWords {
			bestSent, bestLower = sent, lower
			bestWords, bestIdx = n, idx
		}
		start = nextSentenceStart(text, end)
	}
	if bestWords == 0 {
		lower := strings.ToLower(text)
		if n, idx := sentenceMatch(lower, words); n > 0 {
			return cutSentence(text, matchAt(text, lower, idx))
		}
		return ""
	}
	return cutSentence(bestSent, matchAt(bestSent, bestLower, bestIdx))
}

func sentenceMatch(lower string, words []string) (distinct, firstIdx int) {
	firstIdx = -1
	for _, w := range words {
		idx := strings.Index(lower, w)
		if idx < 0 {
			continue
		}
		distinct++
		if firstIdx < 0 || idx < firstIdx {
			firstIdx = idx
		}
	}
	return distinct, firstIdx
}

func nextSentenceStart(text string, end int) int {
	if end < len(text) && text[end] == '\n' {
		return end + 1
	}
	return end
}

// matchAt maps a byte offset i in lower (the lowercase form of text) back to
// its byte offset in text by counting runes.
func matchAt(text, lower string, i int) int {
	return byteOfRune(text, utf8.RuneCountInString(lower[:i]))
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

// cutSentence formats one sentence as one line of plain words, cut around the
// match at byte offset at with an ellipsis when longer than sentenceRunes.
func cutSentence(sent string, at int) string {
	runes := []rune(sent)
	match := utf8.RuneCountInString(sent[:at])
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
