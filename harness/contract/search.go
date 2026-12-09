package contract

// SearchResult is the answer of GET RouteSearch: the Sessions of the list
// whose title or conversation holds the text, matched as plain text with no
// regard to case, most recently updated first. The conversation is what the
// person and the Agent said: the person's messages and the replies, as a
// Client shows them, and no tool call, thinking or notice.
type SearchResult struct {
	Sessions []SessionFound `json:"sessions"`
}

// SessionFound is a Session a search found.
type SessionFound struct {
	Session SessionInfo `json:"session"`
	// Count is how many times the conversation holds the text: 0 when only
	// the title does.
	Count int `json:"count"`
	// Matches are the first places of the conversation that hold it, at most
	// 3 and one to an item, in the order of the conversation.
	Matches []Match `json:"matches,omitempty"`
}

// Match is a place of a conversation that holds the text a search looked
// for.
type Match struct {
	// Item is the ID the Session's timeline gives the message or the reply
	// that holds it.
	Item string `json:"item"`
	// Text is the sentence that holds it, as one line of plain text, cut
	// with an ellipsis when it is long.
	Text string `json:"text"`
}
