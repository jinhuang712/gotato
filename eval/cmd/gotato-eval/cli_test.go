package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCLIOperatorCountsRejectedActionAndStopsAtDone(t *testing.T) {
	var output bytes.Buffer
	f := &cliFixture{scenario: "history", daemon: cliDaemon{workspace: "/fixture"}}
	summary := cliSummary{}
	input := strings.NewReader("{\"argv\":[\"--desktop\"]}\n{\"done\":true,\"session_id\":\"case-id\"}\n")
	id, reason, err := runCLIOperator(t.Context(), f, input, json.NewEncoder(&output), &summary)
	if id != "case-id" || reason != "" || err != nil {
		t.Fatalf("operator returned %q %q %v", id, reason, err)
	}
	got := []int{summary.Commands, summary.RejectedActions, summary.FailedActions, summary.HelpReads}
	if !slices.Equal(got, []int{1, 1, 1, 0}) || summary.FirstActionSuccess == nil || *summary.FirstActionSuccess {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestCLIHelpAndFixtureBoundaries(t *testing.T) {
	var out bytes.Buffer
	if err := cliCommand(t.Context(), []string{"--help"}, nil, &out); err != nil || !strings.Contains(out.String(), "argv") {
		t.Fatalf("help %q: %v", out.String(), err)
	}
	for _, scenario := range []string{"history", "recover", "receipt", "steer"} {
		if cliAllowed([]string{"config", "set", "keymap.send", "x"}, "/test", scenario) {
			t.Errorf("%s permitted unrelated writes", scenario)
		}
	}
}

func TestCLILiteralHelpIsAnAction(t *testing.T) {
	for _, argv := range [][]string{{"--", "--help"}, {"session", "message", "id", "--", "--help"}, {"session", "message", "id", "--", "--help", "--json"}} {
		if cliHelpRead(argv, "") {
			t.Errorf("%q was labeled as a help read", argv)
		}
	}
}
