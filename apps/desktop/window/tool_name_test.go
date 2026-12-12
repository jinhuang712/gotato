package window

import "testing"

// A tool the window has no verb for is named in words, not by its ID.
func TestToolNameWritesAnIDAsWords(t *testing.T) {
	for _, c := range []struct{ id, want string }{
		{"weather_lookup", "Weather lookup"},
		{"github__create_issue", "Github create issue"},
		{"createIssue", "Create issue"},
		{"github.getPR", "Github get PR"},
		{"fetch-url", "Fetch url"},
		{"search", "Search"},
		{"___", "___"},
	} {
		if got := toolName(c.id); got != c.want {
			t.Errorf("the tool %q is named %q, want %q", c.id, got, c.want)
		}
	}
}
