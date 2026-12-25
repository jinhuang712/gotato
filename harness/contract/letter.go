package contract

// The kinds of the letters: the letters that tell a model of a Session what its
// person did not say. A Client shows no Item for one.
const (
	// LetterToolsOffered gives a model the tools it runs with call.
	LetterToolsOffered = "tools_offered"
	// LetterWorkspaceContext carries a Session's workspace binding, rules,
	// folder instructions and skill catalog. A Client shows the rules and the
	// place it gives, and not its text.
	LetterWorkspaceContext = "workspace_context"
	// LetterRulesChanged says a rule was added, changed or removed. A Client
	// shows the rules, and not the letter.
	LetterRulesChanged = "rules_changed"
	// LetterRulesActivated gives the rules for the files a Tool call touched,
	// which a Client shows likewise.
	LetterRulesActivated = "rules_activated"
)
