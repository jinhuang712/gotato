package postoffice_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/runtime/host"
)

// TestTheTableListsEveryKindOnce checks the kinds of the table: the runtime's
// and the harness's, each once, and each row with what triggers it.
func TestTheTableListsEveryKindOnce(t *testing.T) {
	want := map[string]postoffice.Writer{
		core.NoticeContinue:               postoffice.WriterRuntime,
		core.NoticeReplyCutOff:            postoffice.WriterRuntime,
		core.NoticeTimeAway:               postoffice.WriterRuntime,
		postoffice.LetterModelChanged:     postoffice.WriterHarness,
		postoffice.LetterWorkspaceContext: postoffice.WriterHarness,
		postoffice.LetterRunStopped:       postoffice.WriterHarness,
		postoffice.LetterSessionRewound:   postoffice.WriterHarness,
		postoffice.LetterRulesChanged:     postoffice.WriterHarness,
		postoffice.LetterRulesActivated:   postoffice.WriterHarness,
		postoffice.LetterSkillChanged:     postoffice.WriterHarness,
		postoffice.LetterToolsOffered:     postoffice.WriterHarness,
		postoffice.LetterSegmentClosed:    postoffice.WriterHarness,
	}
	rows := postoffice.Table()
	if len(rows) != len(want) {
		t.Fatalf("the table has %d rows, want %d", len(rows), len(want))
	}
	for _, row := range rows {
		writer, ok := want[row.Kind]
		if !ok {
			t.Errorf("the table lists %q twice or not as a known kind", row.Kind)
			continue
		}
		delete(want, row.Kind)
		if row.Writer != writer {
			t.Errorf("%s is written by %s, want %s", row.Kind, row.Writer, writer)
		}
		if row.When == "" {
			t.Errorf("%s names nothing that triggers it", row.Kind)
		}
		// A kind of the runtime is reserved, and one of the harness is not: the
		// runtime refuses a reserved kind from a service.
		if reserved := core.ReservedNoticeKind(row.Kind); reserved != (writer == postoffice.WriterRuntime) {
			t.Errorf("%s: reserved is %v, and its writer is %s", row.Kind, reserved, writer)
		}
	}
}

// TestTableReturnsACopy checks that a caller cannot change the table.
func TestTableReturnsACopy(t *testing.T) {
	rows := postoffice.Table()
	rows[0].Kind = "changed"
	if postoffice.Table()[0].Kind == "changed" {
		t.Fatal("a change to the returned rows reached the table")
	}
}

// TestModelChangedKeepsItsText holds the letter to the sentence the Records
// of earlier conversations hold, character for character.
func TestModelChangedKeepsItsText(t *testing.T) {
	letter, ok := postoffice.ModelChanged("s1", "anthropic/claude-haiku-5-5", "openai/gpt-5.5")
	if !ok {
		t.Fatal("a change of model built no letter")
	}
	want := postoffice.Letter{
		SessionID: "s1",
		Kind:      "model_changed",
		Text: wording.Plain("The model answering this conversation changed from anthropic/claude-haiku-5-5 to openai/gpt-5.5. " +
			"The replies above were written by anthropic/claude-haiku-5-5, which was shown the results of its tool calls in full; " +
			"a result may be shown differently now."),
	}
	if !reflect.DeepEqual(letter, want) {
		t.Fatalf("letter:\n got %+v\nwant %+v", letter, want)
	}
}

// TestModelChangedNeedsAChange checks the condition: no letter when no model
// wrote a reply, or when the same model goes on.
func TestModelChangedNeedsAChange(t *testing.T) {
	for _, wrote := range []string{"", "m"} {
		if letter, ok := postoffice.ModelChanged("s1", wrote, "m"); ok {
			t.Errorf("wrote %q, now m: got the letter %+v", wrote, letter)
		}
	}
}

// TestSendHandsTheLetterOnAsWritten checks that the Office changes nothing
// of a letter and returns the runtime's error.
func TestSendHandsTheLetterOnAsWritten(t *testing.T) {
	refused := errors.New("refused")
	var got []host.NoticeRequest
	office := postoffice.New(func(_ context.Context, request host.NoticeRequest) (host.NoticeResult, error) {
		got = append(got, request)
		if request.SessionID == "gone" {
			return host.NoticeResult{}, refused
		}
		return host.NoticeResult{SessionID: request.SessionID, Number: 7}, nil
	})
	text := wording.Join(" ", wording.Plain(" as"), wording.Tell(wording.Fact{Segment: 3}, "written "))
	if err := office.Send(context.Background(), postoffice.Letter{SessionID: "s1", Kind: "k", Text: text}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := office.Send(context.Background(), postoffice.Letter{SessionID: "gone", Kind: "k", Text: text}); !errors.Is(err, refused) {
		t.Fatalf("Send to a Session the runtime refuses: got %v, want the runtime's error", err)
	}
	want := host.NoticeRequest{SessionID: "s1", Kind: "k", Parts: text}
	if len(got) != 2 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("the runtime was handed %+v, want first %+v", got, want)
	}
}

// TestRunStoppedIsForACanceledRunAlone checks the trigger and the letter: a
// Run that ended as canceled has one, with the text the maintainer chose, and
// a Run that ended any other way has none.
func TestRunStoppedIsForACanceledRunAlone(t *testing.T) {
	head := core.NewHeader("s1", "r1", 0)
	letter, ok := postoffice.RunStopped(core.RunEnded{Header: head, Status: core.RunStatusCanceled})
	want := postoffice.Letter{
		SessionID: "s1",
		Kind:      "run_stopped",
		Text:      wording.Plain("The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part."),
	}
	if !ok || !reflect.DeepEqual(letter, want) {
		t.Fatalf("a canceled Run:\n got %+v, %v\nwant %+v", letter, ok, want)
	}
	for _, status := range []core.RunStatus{core.RunStatusCompleted, core.RunStatusFailed, core.RunStatusDeadlineExceeded, core.RunStatusRunning} {
		if letter, ok := postoffice.RunStopped(core.RunEnded{Header: head, Status: status}); ok {
			t.Errorf("a Run that ended as %s got the letter %+v", status, letter)
		}
	}
}

func TestSessionRewoundCatchesStraddlingToolCalls(t *testing.T) {
	num := func(n uint64) core.Header {
		h := core.NewHeader("s1", "r1", 1)
		h.Number = n
		return h
	}
	started := core.ToolStarted{Header: num(5), CallID: "c1", ToolID: "write"}
	ended := core.ToolEnded{Header: num(7), CallID: "c1", ToolID: "write"}
	// Cut at 5: c1 started at 5 and ended at 7 (straddles the cut).
	if _, ok := postoffice.SessionRewound("s1", 5, nil, []core.Event{started, ended}); !ok {
		t.Fatal("straddling tool call missed session_rewound notice")
	}
	// Cut at 5 while c1 is still running (no ToolEnded yet).
	if _, ok := postoffice.SessionRewound("s1", 5, nil, []core.Event{started}); !ok {
		t.Fatal("in-flight tool call missed session_rewound notice")
	}
	// Cut at 7: c1 already ended by 7 and nothing ran after.
	if _, ok := postoffice.SessionRewound("s1", 7, nil, []core.Event{started, ended}); ok {
		t.Fatal("completed tool call before cut unexpectedly triggered session_rewound notice")
	}
}
