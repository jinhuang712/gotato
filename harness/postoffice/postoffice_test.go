package postoffice_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/runtime/host"
)

// TestTheTableListsEveryKindOnce checks the kinds of the table: the runtime's
// two, the harness's one, each once, and each row with what triggers it.
func TestTheTableListsEveryKindOnce(t *testing.T) {
	want := map[string]postoffice.Writer{
		core.NoticeContinue:           postoffice.WriterRuntime,
		core.NoticeTimeAway:           postoffice.WriterRuntime,
		postoffice.NoticeModelChanged: postoffice.WriterHarness,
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
		Text: "The model answering this conversation changed from anthropic/claude-haiku-5-5 to openai/gpt-5.5. " +
			"The replies above were written by anthropic/claude-haiku-5-5, which was shown the results of its tool calls in full; " +
			"a result may be shown differently now.",
	}
	if letter != want {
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
	if err := office.Send(context.Background(), postoffice.Letter{SessionID: "s1", Kind: "k", Text: " as written "}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := office.Send(context.Background(), postoffice.Letter{SessionID: "gone", Kind: "k", Text: "t"}); !errors.Is(err, refused) {
		t.Fatalf("Send to a Session the runtime refuses: got %v, want the runtime's error", err)
	}
	want := host.NoticeRequest{SessionID: "s1", Kind: "k", Text: " as written "}
	if len(got) != 2 || got[0] != want {
		t.Fatalf("the runtime was handed %+v, want first %+v", got, want)
	}
}
