package cli

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// A Desktop run may finish between the CLI's read of the session head
// and admission of its prompt. A live delta can also arrive mid-reply.
func TestOnlyTheSubmittedRunReachesTheCLI(t *testing.T) {
	var out bytes.Buffer
	p := &printer{render: (&options{format: formatJSONL}).renderer(&out), runs: 1, ended: make(chan core.RunEnded, 2)}
	id := p.expect()
	p.apply(core.TextDelta{RunID: "desktop", Text: "secret"})
	p.apply(core.RunStarted{RunID: "desktop", RequestID: "other", Number: 1})
	p.apply(core.RunEnded{RunID: "desktop", Status: core.RunStatusCompleted, Number: 2})
	if out.Len() != 0 || len(p.ended) != 0 {
		t.Fatalf("a foreign run supplied the CLI result: %s", &out)
	}
	p.apply(core.RunStarted{RunID: "mine", RequestID: id, Number: 3})
	p.apply(core.TextDelta{RunID: "mine", Text: "answer"})
	p.apply(core.RunEnded{RunID: "mine", Status: core.RunStatusCompleted, Number: 4})
	if len(p.ended) != 1 || (<-p.ended).RunID != "mine" || !bytes.Contains(out.Bytes(), []byte("answer")) {
		t.Fatalf("own reply lost: %s", &out)
	}
}

// A command that waits for its helpers has read the Session to its end also
// when the last Event is of a kind it does not know.
func TestAnUnknownEventCountsAsRead(t *testing.T) {
	p := newPrinter(conversation{render: (&options{format: formatJSONL}).renderer(io.Discard), prompts: []string{"one"}})
	p.apply(core.RunStarted{RunID: "r", Number: 1})
	p.apply(core.UnknownEvent{Number: 2, EventKind: "later_kind", Raw: []byte("{}")})
	p.apply(core.TextDelta{RunID: "r", Number: 2})
	if p.helpers.seen != 2 {
		t.Errorf("the last Event read is %d, want 2", p.helpers.seen)
	}
}

// Nothing of the Session's past is printed, of a kind the command does not
// know either.
func TestAnUnknownEventOfThePastIsNotPrinted(t *testing.T) {
	var out bytes.Buffer
	p := newPrinter(conversation{render: (&options{format: formatJSONL}).renderer(&out), prompts: []string{"one"}, after: 2})
	for number := range uint64(4) {
		p.apply(core.UnknownEvent{Number: number, EventKind: "later_kind", Raw: fmt.Appendf(nil, `{"number":%d}`, number)})
	}
	if got, want := out.String(), "{\"number\":0}\n{\"number\":3}\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}
