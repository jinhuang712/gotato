package cli

import (
	"bytes"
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
