package main

import (
	"encoding/json"
	"testing"
)

func TestCLIFailedGrades(t *testing.T) {
	for _, scenario := range []string{"history", "receipt", "keymap", "recover"} {
		t.Run(scenario, func(t *testing.T) {
			f := &cliFixture{scenario: scenario, sessionID: "real-id"}
			if reason := f.grade(t.Context(), "real-id"); reason == "" {
				t.Fatal("operator's self-report passed without any objective evidence")
			}
		})
	}
}

func TestCLIHistoryRequiresTwoConsecutivePages(t *testing.T) {
	all := cliEventPage{Epoch: "the-epoch", Head: 30}
	for n := uint64(1); n <= 20; n++ {
		all.Events = append(all.Events, cliEvent{Number: n})
	}
	f := cliFixture{scenario: "history", sessionID: "case-id", initialHistory: all, foundSession: true}
	observe := func(epoch string, events []cliEvent) {
		t.Helper()
		raw, err := json.Marshal(cliEventPage{Epoch: epoch, Head: all.Head, Events: events})
		if err != nil {
			t.Fatal(err)
		}
		f.observe(t.Context(), []string{"session", "events", "case-id"}, cliResult{Stdout: string(raw)})
	}
	observe(all.Epoch, all.Events[:10])
	observe(all.Epoch, all.Events[:10])
	observe("wrong-epoch", all.Events[10:])
	if f.pagesRead != 1 {
		t.Fatalf("counted a repeated page or one from the wrong epoch: %d", f.pagesRead)
	}
	observe(all.Epoch, all.Events[10:])
	if f.pagesRead != 2 {
		t.Fatalf("did not count the consecutive page: %d", f.pagesRead)
	}
}

func TestCLISwapRejectsAnIntermediateUnbind(t *testing.T) {
	f := cliFixture{initialKeys: map[string]string{"send": "a", "follow_up": "b"}, keyRead: cliKeys{"a", "b"}}
	f.checkKeyWrite(map[string]string{"send": "", "follow_up": "b"})
	f.checkKeyWrite(map[string]string{"send": "b", "follow_up": "a"})
	if !f.invalidKeyEdit || f.swapped {
		t.Fatal("accepted a non-atomic swap")
	}
}
