package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// normalized is a stored Event as the stream carried it, as plain values.
func normalized(events []storedFrame) []string {
	out := make([]string, len(events))
	for i, e := range events {
		// A live Event and the same Event read from the Record write their
		// times in different zones: compare the instants.
		for key, value := range e.data {
			if text, ok := value.(string); ok && (key == "time" || key == "created_at") {
				if at, err := time.Parse(time.RFC3339Nano, text); err == nil {
					e.data[key] = at.UTC().Format(time.RFC3339Nano)
				}
			}
		}
		data, _ := json.Marshal(e.data)
		out[i] = fmt.Sprintf("%d %s %s", e.number, e.kind, data)
	}
	return out
}

// follower reads a Session's stream in the background and keeps its stored
// Events and deltas.
type follower struct {
	mu     sync.Mutex
	stored []storedFrame
	deltas []map[string]any
	done   chan struct{}
}

// reached waits until the follower holds a stored Event numbered at least n.
func (fl *follower) reached(t *testing.T, n uint64) []storedFrame {
	t.Helper()
	var held []storedFrame
	reached := testkit.Within(testkit.HangLimit, func() bool {
		var ended bool
		select {
		case <-fl.done:
			ended = true
		default:
		}
		fl.mu.Lock()
		held = slices.Clone(fl.stored)
		fl.mu.Unlock()
		if len(held) > 0 && held[len(held)-1].number >= n {
			return true
		}
		if ended {
			t.Fatalf("the stream ended before Event %d", n)
		}
		return false
	})
	if !reached {
		t.Fatalf("the stream never reached Event %d; it holds %v", n, held)
	}
	return held
}

func follow(f *frames) *follower {
	fl := &follower{done: make(chan struct{})}
	go func() {
		defer close(fl.done)
		for {
			fr, err := f.next()
			if err != nil {
				return
			}
			if fr.comment || fr.event == "" || fr.event == "stream" || fr.event == "reconnect" {
				continue
			}
			var data map[string]any
			if json.Unmarshal([]byte(fr.data), &data) != nil {
				continue
			}
			fl.mu.Lock()
			if classOfFrame(fr) == core.EventClassStored {
				number, _ := data["number"].(float64)
				fl.stored = append(fl.stored, storedFrame{number: uint64(number), kind: fr.event, data: data})
			} else {
				fl.deltas = append(fl.deltas, data)
			}
			fl.mu.Unlock()
		}
	}()
	return fl
}

// playTask plays a reference task's prompts on a new Session, one Run each,
// through the HTTP handler, and reports the Session's last number.
func playTask(t *testing.T, server *httptest.Server, runner *host.Runner, task reftasks.Task, id string) uint64 {
	t.Helper()
	for _, prompt := range task.Prompts {
		body := fmt.Sprintf(`{"prompt":%q}`, prompt)
		resp, err := http.Post(server.URL+"/v1/sessions/"+id+"/runs", "application/json", strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("run = %d", resp.StatusCode)
			return 0
		}
	}
	rec, err := runner.Record(context.Background(), id)
	if err != nil {
		t.Error(err)
		return 0
	}
	return rec.Seq
}

func taskRunner(t *testing.T, task reftasks.Task) (*httptest.Server, *host.Runner) {
	t.Helper()
	runner, err := host.New(workload.WithAgents(host.Config{
		Store: testkit.MemStore(),
	}, []profile.AgentProfile{{
		Name: task.Name, Model: task.Model, Instruction: task.Instruction, Tools: task.Tools, ToolSets: task.ToolSets, Limits: task.Limits,
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	server := httptest.NewServer(httpapi.New(runner))
	t.Cleanup(server.Close)
	return server, runner
}

// resumeStyle makes the query and the headers of a reconnect after the k-th
// stored Event, with the epoch the client was told.
type resumeStyle func(epoch string, k int) (query string, headers map[string]string)

// resumeByAfter resumes with the after parameter.
func resumeByAfter(epoch string, k int) (string, map[string]string) {
	return "?record_epoch=" + epoch + "&after=" + strconv.Itoa(k), map[string]string(nil)
}

// resumeByHeader resumes with the Last-Event-ID header.
func resumeByHeader(epoch string, k int) (string, map[string]string) {
	return "?record_epoch=" + epoch, map[string]string{"Last-Event-ID": strconv.Itoa(k)}
}

// cutReader is a client that is cut after its k-th stored Event and reconnects
// after k, with the epoch it was told.
type cutReader struct {
	k      int
	resume resumeStyle
	epoch  string
	frames *frames
	cut    context.CancelFunc
	// before is what it read until the cut, and after what reads on.
	before []storedFrame
	after  *follower
}

// readAndResume reads until the cut, cuts the connection and opens the next.
func (c *cutReader) readAndResume(t *testing.T, server *httptest.Server, id string) {
	t.Helper()
	c.before = readStored(t, c.frames, c.k)
	c.cut()
	query, headers := c.resume(c.epoch, c.k)
	resp, rf, _ := openSession(t, server, id, query, headers)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resume after %d: %d", c.k, resp.StatusCode)
	}
	c.after = follow(rf)
}

// read is what it read before the cut and after, up to the Event last: no gap,
// no repeat. Deltas sent before the cut are not sent again: those of the resumed
// stream all follow a stored Event numbered at least k.
func (c *cutReader) read(t *testing.T, last uint64) []storedFrame {
	t.Helper()
	var after []storedFrame
	if uint64(c.k) < last {
		after = c.after.reached(t, last)
	}
	c.after.mu.Lock()
	defer c.after.mu.Unlock()
	for _, d := range c.after.deltas {
		if number, _ := d["number"].(float64); uint64(number) < uint64(c.k) {
			t.Errorf("the resumed stream sent a delta that follows Event %v, before the cut at %d", number, c.k)
		}
	}
	return slices.Concat(c.before, after)
}

// cutAndResume plays task once, with one reader that never lets go and one for
// each of cuts, in their order, that is cut after that many stored Events. It
// returns the Events of the uncut reader, and of each cut one its two parts
// joined.
func cutAndResume(t *testing.T, task reftasks.Task, cuts ...int) (uncut []storedFrame, resumed [][]storedFrame) {
	t.Helper()
	server, runner := taskRunner(t, task)
	created, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: task.Name, Messages: task.History})
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID

	_, uf, _ := openSession(t, server, id, "", nil)
	startOf(t, uf)
	whole := follow(uf)

	readers := make([]*cutReader, len(cuts))
	for i, k := range cuts {
		r := &cutReader{k: k, resume: resumeByAfter}
		if k%2 == 0 {
			r.resume = resumeByHeader
		}
		_, r.frames, r.cut = openSession(t, server, id, "", nil)
		if r.epoch = startOf(t, r.frames).RecordEpoch; r.epoch == "" {
			t.Fatal("no epoch")
		}
		readers[i] = r
	}

	final := make(chan uint64, 1)
	go func() { final <- playTask(t, server, runner, task, id) }()
	for _, r := range readers {
		r.readAndResume(t, server, id)
	}
	last := <-final
	if last == 0 {
		t.FailNow()
	}
	uncut = whole.reached(t, last)
	for _, r := range readers {
		resumed = append(resumed, r.read(t, last))
	}
	return uncut, resumed
}

// cutsOfAPlay is how many readers are cut in one play of a task, each in
// another part of it.
const cutsOfAPlay = 4

// TestStreamCutAtEveryEventResumesEqualToAnUncutOne is the Phase 5 exit test,
// over HTTP: for each Event of each reference task, a Session's stream is cut
// after that Event and resumed after its number, and what the client read, the
// part before the cut and the part after, is the same as what a stream that
// was never cut read: the same stored Events, in the same order, numbered from
// 1 with no gap and no repeat.
func TestStreamCutAtEveryEventResumesEqualToAnUncutOne(t *testing.T) {
	t.Parallel()
	for _, task := range reftasks.ReferenceTasks() {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			calibration, _ := cutAndResume(t, task)
			total := len(calibration)
			if total < 6 {
				t.Fatalf("a play made only %d Events", total)
			}
			t.Logf("%d Events, a cut after each", total)
			plays := (total + cutsOfAPlay - 1) / cutsOfAPlay
			for first := 1; first <= plays; first++ {
				var cuts []int
				for k := first; k <= total; k += plays {
					cuts = append(cuts, k)
				}
				t.Run(strings.Trim(fmt.Sprint(cuts), "[]"), func(t *testing.T) {
					t.Parallel()
					uncut, resumed := cutAndResume(t, task, cuts...)
					for i, e := range uncut {
						if e.number != uint64(i+1) {
							t.Fatalf("cuts after %v: the uncut stream has Event %d at place %d", cuts, e.number, i+1)
						}
					}
					want := normalized(uncut)
					for i, k := range cuts {
						if got := normalized(resumed[i]); !slices.Equal(got, want) {
							t.Errorf("cut after %d: the resumed stream differs from the uncut one (%d Events, uncut %d); first difference: %s", k, len(got), len(want), firstDifference(got, want))
						}
					}
				})
			}
		})
	}
}

func firstDifference(got, want []string) string {
	for i := range min(len(got), len(want)) {
		if got[i] != want[i] {
			return fmt.Sprintf("at place %d:\n got  %s\n want %s", i+1, got[i], want[i])
		}
	}
	return "one is a prefix of the other"
}
