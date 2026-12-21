package harness

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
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
		session := h.sessionInfo(ctx, info, h.remember(info.ID, factsOf(info.Metadata, info.Runs, info.CreatedAt)))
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
			found.Matches = append(found.Matches, contract.Match{Item: it.id, By: it.by, Text: bestSentence(it.text, lower, words)})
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

// wordHit is where a word of a search stands in a text, in bytes of the
// text, and the start of its sentence.
type wordHit struct {
	word               string
	at, length, starts int
}

// bestSentence is the sentence of text, whose lower case is lower, that
// holds the most of words, the first of those that hold as many, cut around
// its first match. The words that hit one sentence give it once.
func bestSentence(text, lower string, words []string) string {
	hits := wordHits(text, lower, words)
	best, bestWords := 0, 0
	for i := 0; i < len(hits); {
		j, seen := i, map[string]bool{}
		for ; j < len(hits) && hits[j].starts == hits[i].starts; j++ {
			seen[hits[j].word] = true
		}
		if len(seen) > bestWords {
			best, bestWords = i, len(seen)
		}
		i = j
	}
	return sentenceAround(text, hits[best].at, hits[best].length)
}

// wordHits lists every place lower holds a word of words, in the order they
// stand in text, each with the start of its sentence.
func wordHits(text, lower string, words []string) []wordHit {
	var hits []wordHit
	for _, w := range words {
		for from := 0; ; {
			i := strings.Index(lower[from:], w)
			if i < 0 {
				break
			}
			at, length := matchAt(text, lower, from+i, len(w))
			hits = append(hits, wordHit{word: w, at: at, length: length, starts: sentenceStart(text, at)})
			from += i + len(w)
		}
	}
	slices.SortFunc(hits, func(a, b wordHit) int { return cmp.Compare(a.at, b.at) })
	return hits
}

// matchAt is where the n bytes at i of lower, the text in lower case, stand
// in text, and how many bytes long they are there. Lower case changes the
// bytes of some letters but never their number, so the match is found again
// by counting letters.
func matchAt(text, lower string, i, n int) (at, length int) {
	start := byteOfRune(text, utf8.RuneCountInString(lower[:i]))
	end := byteOfRune(text, utf8.RuneCountInString(lower[:i+n]))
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
