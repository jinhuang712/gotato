package contract

import (
	"slices"
	"strings"
)

// Who said a text a search found: the person, in a message, or the Agent, in
// a reply. A search asks for one of them with the query "by", and for both
// without it.
const (
	SaidByPerson = "person"
	SaidByAgent  = "agent"
)

// SearchQuery is what GET RouteSearch looks for: the text, in the query "q",
// and who said it, in the query "by": SaidByPerson, SaidByAgent, or empty
// for both, which finds a title too.
type SearchQuery struct {
	Text string
	By   string
}

// SearchResult is the answer of GET RouteSearch: the Sessions of the list
// whose title and conversation hold every word of the text between them,
// each matched as plain text with no regard to case, most recently updated
// first. The conversation is what the
// person and the Agent said: the person's messages and the replies, as a
// Client shows them, and no tool call, thinking or notice.
type SearchResult struct {
	Sessions []SessionFound `json:"sessions"`
}

// SessionFound is a Session a search found.
type SessionFound struct {
	Session SessionInfo `json:"session"`
	// Count is how many times the conversation holds a word of the text: 0
	// when only the title does.
	Count int `json:"count"`
	// Matches are the first places of the conversation that hold it, at most
	// 3 and one to an item, in the order of the conversation.
	Matches []Match `json:"matches,omitempty"`
}

// SearchWords returns the words a search looks for in text: each run of it
// between spaces, in lower case, once each, in the order they first stand.
func SearchWords(text string) []string {
	var words []string
	for w := range strings.FieldsSeq(strings.ToLower(text)) {
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	return words
}

// Match is a place of a conversation that holds the text a search looked
// for.
type Match struct {
	// Item is the ID the Session's timeline gives the message or the reply
	// that holds it.
	Item string `json:"item"`
	// By says who said it: SaidByPerson or SaidByAgent.
	By string `json:"by"`
	// Text is the sentence of the item that holds the most of its words,
	// the first of those that hold as many, as one line of plain text, cut
	// with an ellipsis when it is long.
	Text string `json:"text"`
}
