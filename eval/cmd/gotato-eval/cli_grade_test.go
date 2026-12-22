package main

import (
	"encoding/json"
	"testing"
)

func TestCLIFailedGrades(t *testing.T) {
	for _, scenario := range []string{"history", "receipt", "keymap", "recover"} {
		t.Run(scenario, func(t *testing.T) {
			f := &cliFixture{scenario: scenario, observed: cliObserved{sessionID: "real-id"}}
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
	f := cliFixture{scenario: "history", observed: cliObserved{sessionID: "case-id", initialHistory: all, foundSession: true}}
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
	if f.observed.pagesRead != 1 {
		t.Fatalf("counted a repeated page or one from the wrong epoch: %d", f.observed.pagesRead)
	}
	observe(all.Epoch, all.Events[10:])
	if f.observed.pagesRead != 2 {
		t.Fatalf("did not count the consecutive page: %d", f.observed.pagesRead)
	}
}

func TestCLIHistoryRejectsOtherReads(t *testing.T) {
	all := cliEventPage{Epoch: "the-epoch", Head: 30}
	for n := uint64(1); n <= 20; n++ {
		all.Events = append(all.Events, cliEvent{Number: n})
	}
	page := func(epoch string, head uint64, events []cliEvent) cliEventPage {
		return cliEventPage{Epoch: epoch, Head: head, Events: events}
	}
	for _, tc := range []struct {
		name, id string
		unlisted bool
		page     cliEventPage
		want     int
	}{
		{name: "the first page", id: "case-id", page: page(all.Epoch, all.Head, all.Events[:10]), want: 1},
		{name: "no session list", id: "case-id", unlisted: true, page: page(all.Epoch, all.Head, all.Events[:10])},
		{name: "another session", id: "other-id", page: page(all.Epoch, all.Head, all.Events[:10])},
		{name: "another epoch", id: "case-id", page: page("other-epoch", all.Head, all.Events[:10])},
		{name: "a changed history", id: "case-id", page: page(all.Epoch, all.Head+1, all.Events[:10])},
		{name: "a short page", id: "case-id", page: page(all.Epoch, all.Head, all.Events[:9])},
		{name: "a long page", id: "case-id", page: page(all.Epoch, all.Head, all.Events)},
		{name: "a skipped page", id: "case-id", page: page(all.Epoch, all.Head, all.Events[10:])},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := cliFixture{scenario: "history", observed: cliObserved{sessionID: "case-id", initialHistory: all, foundSession: !tc.unlisted}}
			raw, err := json.Marshal(tc.page)
			if err != nil {
				t.Fatal(err)
			}
			f.observe(t.Context(), []string{"session", "events", tc.id}, cliResult{Stdout: string(raw)})
			if f.observed.pagesRead != tc.want {
				t.Fatalf("counted %d pages, want %d", f.observed.pagesRead, tc.want)
			}
		})
	}
}

func TestCLISwapRejectsAnIntermediateUnbind(t *testing.T) {
	o := cliObserved{initialKeys: map[string]string{"send": "a", "follow_up": "b"}, keyRead: cliKeys{"a", "b"}}
	o.checkKeyWrite(map[string]string{"send": "", "follow_up": "b"})
	o.checkKeyWrite(map[string]string{"send": "b", "follow_up": "a"})
	if !o.invalidKeyEdit || o.swapped {
		t.Fatal("accepted a non-atomic swap")
	}
}
