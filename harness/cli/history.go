package cli

import (
	"context"
	"flag"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const historyPreviewRunes = 100

type sessionHistory struct {
	SessionID string       `json:"session_id"`
	Epoch     string       `json:"record_epoch"`
	Head      uint64       `json:"head"`
	Runs      []historyRun `json:"runs"`
}

type historyRun struct {
	Run       int              `json:"run"`
	RunID     models.RunID     `json:"run_id"`
	Status    core.RunStatus   `json:"status"`
	BeforeSeq uint64           `json:"before_seq"`
	StartSeq  uint64           `json:"start_seq"`
	EndSeq    uint64           `json:"end_seq"`
	MessageID models.MessageID `json:"message_id,omitempty"`
	Prompt    string           `json:"prompt,omitempty"`
	Reply     string           `json:"reply,omitempty"`
	Rewound   bool             `json:"rewound,omitempty"`
	Steps     []historyStep    `json:"steps"`
}

type historyStep struct {
	Seq       uint64            `json:"seq"`
	Kind      string            `json:"kind"`
	MessageID models.MessageID  `json:"message_id,omitempty"`
	Source    string            `json:"source,omitempty"`
	CallID    models.ToolCallID `json:"call_id,omitempty"`
	Tool      string            `json:"tool,omitempty"`
	Tools     []string          `json:"tools,omitempty"`
	Status    string            `json:"status,omitempty"`
	Preview   string            `json:"preview,omitempty"`
}

type rewindSpan struct{ kept, seq uint64 }

func sessionHistoryOperation() operation {
	var limit int
	return operation{
		path: "session history", form: "ID [--limit N]", args: []argument{required("ID")},
		flags:  func(f *flag.FlagSet) { f.IntVar(&limit, "limit", 0, "maximum runs from the end (zero for all)") },
		effect: effectRead, out: object("session_id record_epoch head runs"), example: `"$id"`,
		summary: "List runs and entry numbers for forking.",
		note:    "Use runs[].before_seq, end_seq or steps[].seq with session fork --at, or runs[].message_id with --before.",
		describe: func(m *manual) {
			m.IO["follow"] = false
			m.IO["next_argv"] = []string{"session", "fork", "ID", "--at", "SEQ"}
		},
		run: func(ctx context.Context, in *input) error {
			if err := checkLimit(limit); err != nil {
				return err
			}
			return in.ask(ctx, func(c *client.Client) (any, error) { return historyOf(ctx, c, in.arg(0), limit) })
		},
	}
}

func historyOf(ctx context.Context, c *client.Client, session string, limit int) (sessionHistory, error) {
	b := historyBuilder{runs: []historyRun{}, open: -1, calls: map[models.ToolCallID]string{}}
	epoch, head, err := storedEvents(ctx, c, session, client.Position{}, func(event core.Event) bool {
		b.apply(event)
		return true
	})
	return b.finish(session, epoch, head, limit), err
}

type historyBuilder struct {
	runs    []historyRun
	open    int
	calls   map[models.ToolCallID]string
	rewinds []rewindSpan
}

func (b *historyBuilder) finish(id, epoch string, head uint64, limit int) sessionHistory {
	b.markRewound(head)
	runs := b.runs
	if limit > 0 && len(runs) > limit {
		runs = runs[len(runs)-limit:]
	}
	return sessionHistory{SessionID: id, Epoch: epoch, Head: head, Runs: runs}
}

func (b *historyBuilder) apply(event core.Event) {
	switch e := event.(type) {
	case core.RunStarted:
		b.startRun(e)
	case core.MessageCommitted:
		b.commitMessage(e)
	case core.ReplyEnded:
		b.recordReply(e.Number, "reply", e.Message)
	case core.ReplyCutOff:
		b.recordReply(e.Number, "reply_cut_off", e.Message)
	case core.ToolResultCommitted:
		b.recordToolResult(e)
	case core.CompactionEnded:
		b.recordStep(historyStep{Seq: e.Number, Kind: "compaction"})
	case core.RunEnded:
		b.endRun(e)
	case core.SessionRewound:
		b.rewinds = append(b.rewinds, rewindSpan{kept: e.Kept, seq: e.Number})
	}
}

func (b *historyBuilder) startRun(e core.RunStarted) {
	before := uint64(0)
	if e.Number > 0 {
		before = e.Number - 1
	}
	b.runs = append(b.runs, historyRun{
		Run: len(b.runs) + 1, RunID: e.RunID, Status: core.RunStatusRunning,
		BeforeSeq: before, StartSeq: e.Number, EndSeq: e.Number, Steps: []historyStep{},
	})
	b.open = len(b.runs) - 1
}

func (b *historyBuilder) commitMessage(e core.MessageCommitted) {
	if b.open < 0 {
		return
	}
	text, _, _ := contract.SenderText(models.TextOf(e.Message))
	preview := clipPreview(text)
	run := &b.runs[b.open]
	if run.MessageID == "" {
		run.MessageID = e.Message.ID
		run.Prompt = preview
	}
	b.recordStep(historyStep{Seq: e.Number, Kind: "message", MessageID: e.Message.ID, Source: string(e.Source), Preview: preview})
}

func (b *historyBuilder) recordReply(seq uint64, kind string, msg models.Message) {
	var tools []string
	for _, call := range msg.ToolCalls {
		b.calls[call.ID] = call.ToolID
		tools = append(tools, call.ToolID)
	}
	if b.open < 0 {
		return
	}
	preview := clipPreview(models.TextOf(msg))
	if preview != "" {
		b.runs[b.open].Reply = preview
	}
	b.recordStep(historyStep{Seq: seq, Kind: kind, MessageID: msg.ID, Tools: tools, Preview: preview})
}

func (b *historyBuilder) recordToolResult(e core.ToolResultCommitted) {
	if b.open < 0 || e.Message.ToolResult == nil {
		return
	}
	tr := e.Message.ToolResult
	b.recordStep(historyStep{
		Seq: e.Number, Kind: "tool_result", CallID: tr.CallID, Tool: b.calls[tr.CallID],
		Status: string(tr.Status), Preview: toolStepPreview(e.Message),
	})
}

func (b *historyBuilder) recordStep(step historyStep) {
	if b.open < 0 {
		return
	}
	run := &b.runs[b.open]
	run.Steps = append(run.Steps, step)
	run.EndSeq = step.Seq
}

func (b *historyBuilder) endRun(e core.RunEnded) {
	if b.open < 0 {
		return
	}
	b.runs[b.open].Status = e.Status
	b.runs[b.open].EndSeq = e.Number
	b.open = -1
}

func (b *historyBuilder) markRewound(head uint64) {
	hi := head
	for _, span := range slices.Backward(b.rewinds) {
		if span.seq > hi {
			continue
		}
		for j := range b.runs {
			if b.runs[j].StartSeq > span.kept && b.runs[j].StartSeq <= span.seq {
				b.runs[j].Rewound = true
			}
		}
		hi = span.kept
	}
}

func toolStepPreview(msg models.Message) string {
	if msg.ToolResult != nil {
		if path := msg.ToolResult.Metadata[contract.MetaPath]; path != "" {
			return path
		}
	}
	return clipPreview(models.TextOf(msg))
}

func clipPreview(text string) string {
	compact := strings.Join(strings.Fields(text), " ")
	runes := []rune(compact)
	if len(runes) <= historyPreviewRunes {
		return compact
	}
	return string(runes[:historyPreviewRunes]) + "…"
}
