package main

import (
	"testing"
)

func TestCLIAdmission(t *testing.T) {
	for _, argv := range [][]string{
		{"--json-errors", "session", "list", "--json"},
		{"--help", "config", "providers", "sign-in"},
		{"session", "list", "--dir", "."},
		{"--format=json", "-o", "answer.txt", "write the receipt"},
		{"--prompt-file", "-"},
		{"--", "--desktop"}, // literal prompt text
	} {
		if !cliAllowed(argv, "/fixture", "receipt") {
			t.Errorf("rejected safe argv %q", argv)
		}
	}
	for _, argv := range [][]string{
		{"daemon"}, {"--open-session", "id"}, {"--desktop", "hello"},
		{"--json-errors", "--desktop=true", "hello"},
		{"config", "providers", "sign-in", "chatgpt"},
		{"config", "mcp", "check", "unknown"},
		{"config", "set", "keymap.send", "Enter", "theme", "dark"},
		{"session", "open", "id", "--help"},
		{"--format", "json", "--model", "anthropic/haiku", "hello"},
		{"session", "list", "--dir", "/outside"},
		{"--prompt-file=/outside"},
		{"--output-last-message", "../answer.txt", "hello"},
		{"-C", "/outside", "-o", "answer.txt", "hello"},
		{"--file", "/outside", "hello"},
		{"run", "--desktop", "hello"},
	} {
		if cliAllowed(argv, "/fixture", "receipt") {
			t.Errorf("accepted argv outside the fixture %q", argv)
		}
	}
	if cliAllowed([]string{"hello"}, "/fixture", "keymap") {
		t.Fatal("keymap accepted a model prompt")
	}
}
