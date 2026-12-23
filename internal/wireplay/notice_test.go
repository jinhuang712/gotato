package wireplay

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// toldBetween prompts a Session of client, tells it of a shipped order, and
// prompts it again, each prompt in turn. The notice goes out after the second
// prompt.
func toldBetween(t *testing.T, w fakeWire, first string, then ...string) []wiretest.Request {
	t.Helper()
	fake, client := newFake(t, w)
	session, _ := newSession(t, client, core.WithInstruction("be brief"))
	ctx := context.Background()
	prompt := func(text string) {
		if result, err := session.Prompt(ctx, models.UserMessage(text)); err != nil || result.Status != core.RunStatusCompleted {
			t.Errorf("the prompt %q: %+v, %v", text, result, err)
		}
	}
	prompt(first)
	if _, err := session.Notice(ctx, "order_update", "the order shipped"); err != nil {
		t.Fatal(err)
	}
	for _, text := range then {
		prompt(text)
	}
	requests := fake.Requests()
	if len(requests) != 1+len(then) {
		t.Fatalf("%d requests, want one a prompt", len(requests))
	}
	return requests
}

// told is the notice of toldBetween as a request's JSON holds it.
const told = `\u003csystem:order_update\u003ethe order shipped\u003c/system:order_update\u003e`

// The model of a Session reads a notice in the user's turn on every wire API,
// so the fake sees no system or developer message in the middle, and accepts
// the user turns, two in a row on the way.
func TestANoticeOfASessionGoesInAUserTurnOnEachWireAPI(t *testing.T) {
	for _, w := range fakeWires {
		t.Run(w.name, func(t *testing.T) {
			got := toldBetween(t, w, "first", "second")[1]
			if len(got.MidSystem) != 0 || !strings.Contains(mustJSON(t, got.JSON), told) || got.UserText != "second" {
				t.Fatalf("mid-conversation %v, user text %q, body %s", got.MidSystem, got.UserText, got.Body)
			}
		})
	}
}

// A notice of a Session on a model that takes a system message in
// mid-conversation reaches the provider as one, after the prompt it follows,
// and the provider, which refuses one out of place, takes it. The next
// request holds it in the same form, so the reasoning written after it is
// taken back.
func TestANoticeOfASessionIsASystemMessageWhereTheModelTakesOne(t *testing.T) {
	takesSystem := anthropicWire
	takesSystem.facts = models.ModelFacts{MidSystem: true}
	requests := toldBetween(t, takesSystem, "hello", "hello again [quirk:reasoning]", "and again [quirk:reasoning]")
	for i, request := range requests[1:] {
		messages, _ := request.JSON["messages"].([]any)
		if !slices.Equal(request.MidSystem, []int{3}) || !strings.Contains(mustJSON(t, messages[3]), told) {
			t.Errorf("request %d has its system messages at %v, want the notice after the prompt: %s", i+2, request.MidSystem, request.Body)
		}
	}
	if !strings.Contains(string(requests[2].Body), thinks) {
		t.Error("the last request replays no reasoning, so it does not show that the reasoning after the notice is taken back")
	}
}

// A provider binds reasoning to the system part it was written under, and
// refuses it under another. A notice that enters a Session after a reply with
// reasoning leaves the system part as it was, so the next request is taken
// from a model that states no fact.
func TestANoticeLeavesTheSystemPartOfEarlierReasoningAsItWas(t *testing.T) {
	statesNothing := anthropicWire
	statesNothing.facts = models.ModelFacts{}
	requests := toldBetween(t, statesNothing, "hello [quirk:reasoning]", "hello [quirk:reasoning]")
	if a, b := mustJSON(t, requests[0].JSON["system"]), mustJSON(t, requests[1].JSON["system"]); a != b {
		t.Errorf("the system part changed with the notice\nbefore: %s\n after: %s", a, b)
	}
	if !strings.Contains(string(requests[1].Body), thinks) {
		t.Error("the request after the notice replays no reasoning, so it proves nothing")
	}
}
