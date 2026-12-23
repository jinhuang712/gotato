package store_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// stallModel streams three 3000-byte deltas and then waits, as a model does
// when the process that called it stops.
type stallModel struct{ sent chan struct{} }

type stallStream struct {
	n    int
	sent chan struct{}
}

func (m stallModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return &stallStream{sent: m.sent}, nil
}

// Config states nothing: no window, no retention, no sampling.
func (m stallModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (s *stallStream) Recv(ctx context.Context) (models.ModelEvent, error) {
	s.n++
	if s.n <= 3 {
		return models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: strings.Repeat("x", 3000)}, nil
	}
	if s.n == 4 {
		close(s.sent)
	}
	<-ctx.Done()
	return models.ModelEvent{}, ctx.Err()
}

func (s *stallStream) Close() error { return nil }

// promptInFlight starts a Run of a Session of transcript with a model that does
// not finish. It returns the Session, and stop, which cancels the Run and waits
// for it to end.
func promptInFlight(t *testing.T, transcript core.Transcript, model models.Model, prompt string) (live *core.Session, stop func()) {
	t.Helper()
	live, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(transcript))
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = live.Prompt(runCtx, models.UserMessage(prompt))
	}()
	return live, func() {
		cancel()
		<-done
	}
}

func cutOffTexts(messages []models.Message) []string {
	var out []string
	for _, message := range messages {
		if message.StopReason == models.StopReasonCutOff {
			out = append(out, models.TextOf(message))
		}
	}
	return out
}

// A Writer that stops in the middle of a streaming reply loses at most the last
// part: the Instance that takes the Session over rebuilds the Cut-off reply from
// the parts kept, writes it as a fact, and every later load has it too.
func TestTakeoverRebuildsTheCutOffReplyFromItsParts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	rec := record.New()
	if _, err := store.CreateWriter(ctx, st, rec, "a", store.WithIdle()); err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(ctx, st, rec.ID(), "a")
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan struct{})
	live, stop := promptInFlight(t, writer, stallModel{sent: sent}, "hi")
	<-sent
	waitStored(t, st, rec.ID(), core.EventKindReplyPartKept, 1)

	requireInFlightLoadHoldsParts(t, st, rec.ID())

	// The Instance that held the Session stopped: another one takes it over,
	// with one Load and no Log: the Load holds the parts.
	counting := &countingRecords{Records: st}
	opened, err := store.OpenWriter(ctx, counting, rec.ID(), "b")
	if err != nil {
		t.Fatal(err)
	}
	if loads, logs := counting.counts(); loads != 1 || logs != 0 {
		t.Fatalf("OpenWriter made %d Loads and %d Logs, want 1 and 0", loads, logs)
	}
	stop()
	_ = live.Close(ctx)
	want := strings.Repeat("x", 6000) // the two deltas of the last part; the third was never written
	if got := cutOffTexts(opened.Record().Messages()); len(got) != 1 || got[0] != want {
		t.Fatalf("OpenWriter's Messages hold %d Cut-off replies %v, want one of %d bytes", len(got), len(got), len(want))
	}
	if err := opened.Release(ctx); err != nil {
		t.Fatal(err)
	}
	requireLoadsHoldOneCut(t, st, rec.ID(), len(want))
	requireOneCutToldOnce(t, st, rec.ID())
}

// requireInFlightLoadHoldsParts checks that while a Run is in flight a load
// holds its run_started and the parts of the reply, as facts.
func requireInFlightLoadHoldsParts(t *testing.T, st store.Records, id string) {
	t.Helper()
	inFlight, err := st.Load(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []core.EventKind
	for _, entry := range inFlight.Entries {
		kinds = append(kinds, entry.Kind)
	}
	if !slices.Contains(kinds, core.EventKindRunStarted) || !slices.Contains(kinds, core.EventKindReplyPartKept) || !heldOf(t, inFlight) {
		t.Fatalf("a load of a Record with a Run in flight holds %v (held %v), want run_started and reply_part_kept, and the Record held", kinds, heldOf(t, inFlight))
	}
}

// requireLoadsHoldOneCut checks that every kind of load holds one Cut-off reply
// of length bytes.
func requireLoadsHoldOneCut(t *testing.T, st store.Records, id string, length int) {
	t.Helper()
	ctx := context.Background()
	for name, load := range map[string]func() (*record.Record, error){
		"Open": func() (*record.Record, error) { return store.Open(ctx, st, id) },
		"View": func() (*record.Record, error) { return store.View(ctx, st, id) },
	} {
		loaded, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cutOffTexts(loaded.Messages()); len(got) != 1 || len(got[0]) != length {
			t.Fatalf("%s holds %d Cut-off replies, want one of %d bytes", name, len(got), length)
		}
	}
}

// requireOneCutToldOnce checks that the log holds one Cut-off reply and one
// notice of it.
func requireOneCutToldOnce(t *testing.T, st store.Records, id string) {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	cut, told := 0, 0
	for _, event := range events {
		switch e := event.(type) {
		case core.ReplyCutOff:
			cut++
		case core.NoticeCommitted:
			if e.Message.Notice.Kind == core.NoticeReplyCutOff {
				told++
			}
		}
	}
	if cut != 1 || told != 1 {
		t.Fatalf("the Record holds %d reply_cut_off Events and %d notices of a cut, want 1 and 1", cut, told)
	}
}

// A Record that is not stored keeps no parts of a reply: they exist so that a
// crash loses little, and nothing is stored.
func TestUnstoredRecordKeepsNoReplyParts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rec := record.New()
	sent := make(chan struct{})
	live, stop := promptInFlight(t, rec, stallModel{sent: sent}, "hi")
	defer func() { _ = live.Close(ctx) }()
	<-sent
	stop()
	for _, event := range rec.Events() {
		if event.Kind() == core.EventKindReplyPartKept {
			t.Fatalf("an unstored Record holds %s", event.Kind())
		}
	}
}

// countStored counts the stored Events of a kind in a Session's Record.
func countStored(t *testing.T, st store.Records, id string, kind core.EventKind) int {
	t.Helper()
	stored, err := store.StoredEvents(context.Background(), st, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range stored {
		if event.Kind() == kind {
			count++
		}
	}
	return count
}

// waitStored waits until the stored Events of a Session hold at least n of a
// kind. The Session stages its writes, so a test that acts on what the Record
// holds waits for it instead of guessing a delay.
func waitStored(t *testing.T, st store.Records, id string, kind core.EventKind, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		count := countStored(t, st, id, kind)
		if count >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the Record of %s never held %d %s Events (has %d)", id, n, kind, count)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestViewRebuildsACutOffReplyFromItsParts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, writer, models.UserMessage("question"))
	for _, text := range []string{"half an ", "answer"} {
		if _, err := writer.Write(ctx, []core.Event{core.ReplyPartKept{Header: journaltest.Header(), MessageID: "reply-1", Text: text}}); err != nil {
			t.Fatal(err)
		}
	}
	// The instance stops mid-stream; another one takes the Session over.
	next, err := store.OpenWriter(ctx, st, writer.ID(), "instance-b")
	if err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, next, models.UserMessage("again"))
	view, err := store.View(ctx, st, writer.ID())
	if err != nil {
		t.Fatal(err)
	}
	messages := view.Messages()
	if len(messages) != 4 || messages[1].StopReason != models.StopReasonCutOff || models.TextOf(messages[1]) != "half an answer" || models.TextOf(messages[3]) != "again" {
		t.Fatalf("view = %+v, want the cut-off reply and the notice of its cut between the two prompts", messages)
	}
	// The takeover tells the cut, so the next request holds the reply as far
	// as it got and a line that says it stops there.
	told := messages[2]
	if told.Role != models.RoleNotice || told.Notice == nil || told.Notice.Kind != core.NoticeReplyCutOff ||
		told.Notice.Source != models.NoticeSourceGotato || told.Notice.CausedBy == 0 || models.TextOf(told) != "The reply above was cut off here." {
		t.Fatalf("the notice of the cut = %+v", told)
	}
	sent := core.ForModel(messages)
	if len(sent) != 4 || models.TextOf(sent[1]) != "half an answer" || models.TextOf(sent[2]) != `<system:reply_cut_off>The reply above was cut off here.</system:reply_cut_off>` {
		t.Fatalf("the model is sent %+v, want the cut-off reply and its notice", sent)
	}
	// The parts are facts: the takeover read them and wrote the Cut-off
	// reply, so a load holds what the whole log holds.
	facts, err := store.Open(ctx, st, writer.ID())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(facts.Messages(), messages) {
		t.Fatalf("facts = %+v, want what the whole log holds, %+v", facts.Messages(), messages)
	}
}

type blockModel struct{ started chan struct{} }

func (m blockModel) Stream(ctx context.Context, _ models.ModelRequest) (models.ModelStream, error) {
	close(m.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

// Config states nothing: no window, no retention, no sampling.
func (m blockModel) Config() models.ModelConfig { return models.ModelConfig{} }

// playRefusedReply plays a Run of the Session whose reply passes the Message
// limit, and releases the Writer.
func playRefusedReply(t *testing.T, st store.Records, id string) {
	t.Helper()
	ctx := context.Background()
	writer, err := store.OpenWriter(ctx, st, id, "a")
	if err != nil {
		t.Fatal(err)
	}
	limits := core.DefaultLimits()
	limits.MaxMessageBytes = 2000
	big := testkit.NewFakeModel(testkit.Text(strings.Repeat("y", 5000)))
	first, err := core.NewSession(context.Background(), core.WithModel(big), core.WithTranscript(writer), core.WithLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	if result, _ := first.Prompt(ctx, models.UserMessage("p1")); result.Status != core.RunStatusFailed {
		t.Fatalf("the first Run is %s, want failed on the Message limit", result.Status)
	}
	_ = first.Close(ctx)
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
}

// A reply that a limit refuses leaves parts of its text and no Message. When a
// later Run crashes, the load that reads the log for that Run rebuilds only the
// parts of the Run that never ended: the refused reply is not brought back into
// the middle of the history, and every kind of load agrees.
func TestRefusedReplyPartsDoNotReappearAfterACrash(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	rec := record.New()
	if _, err := store.CreateWriter(ctx, st, rec, "a", store.WithIdle()); err != nil {
		t.Fatal(err)
	}
	playRefusedReply(t, st, rec.ID())

	second, err := store.OpenWriter(ctx, st, rec.ID(), "a")
	if err != nil {
		t.Fatal(err)
	}
	turnsBefore := countStored(t, st, rec.ID(), core.EventKindTurnStarted)
	started := make(chan struct{})
	live, stop := promptInFlight(t, second, blockModel{started}, "p2")
	<-started
	waitStored(t, st, rec.ID(), core.EventKindTurnStarted, turnsBefore+1)

	taken, err := store.OpenWriter(ctx, st, rec.ID(), "b") // the crash: B takes over
	if err != nil {
		t.Fatal(err)
	}
	stop()
	_ = live.Close(ctx)
	if err := taken.Release(ctx); err != nil {
		t.Fatal(err)
	}
	for name, messages := range map[string][]models.Message{"OpenWriter": taken.Record().Messages()} {
		if got := cutOffTexts(messages); len(got) != 0 {
			t.Fatalf("%s brought back %d refused replies: %v", name, len(got), messages)
		}
	}
	open, err := store.Open(ctx, st, rec.ID())
	if err != nil {
		t.Fatal(err)
	}
	view, err := store.View(ctx, st, rec.ID())
	if err != nil {
		t.Fatal(err)
	}
	if a, b, c := len(taken.Record().Messages()), len(open.Messages()), len(view.Messages()); a != b || b != c || a != 2 {
		t.Fatalf("OpenWriter has %d Messages, Open %d, View %d; want 2 each", a, b, c)
	}
}
