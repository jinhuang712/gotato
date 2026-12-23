package workload_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// faultStore counts the writes made through it. Once crashAfter writes have
// succeeded, every later write fails, and so does every renewal of the
// instance's Liveness row, as if the instance died there, and the row is
// removed at that moment, as if it had expired, so the next instance takes the
// Sessions over without waiting for a TTL. When record is set, it keeps the
// Transcript the store held after each write.
type faultStore struct {
	store.Records
	store.Liveness

	crashAfter int
	rec        bool

	mu       sync.Mutex
	writes   int
	states   [][]models.Message
	instance string // the ID of the Liveness row the Runner renews
	buried   bool
}

func (s *faultStore) store() store.Store { return store.Store{Records: s, Liveness: s} }

// bury removes the dead instance's row once, as its expiry would.
func (s *faultStore) bury(ctx context.Context) {
	s.mu.Lock()
	row, buried := s.instance, s.buried
	s.buried = true
	s.mu.Unlock()
	if row != "" && !buried {
		_ = s.Liveness.Beat(ctx, store.InstanceRow{ID: row}, 0)
	}
}

func (s *faultStore) write(ctx context.Context, id string, do func() error) error {
	s.mu.Lock()
	if s.crashAfter > 0 && s.writes >= s.crashAfter {
		s.mu.Unlock()
		s.bury(ctx)
		return errCrashed
	}
	s.mu.Unlock()
	if err := do(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	if s.rec {
		stored, err := store.Open(ctx, s.Records, id)
		if err != nil {
			return err
		}
		s.states = append(s.states, stored.Messages())
	}
	return nil
}

func (s *faultStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.mu.Lock()
	s.instance = row.ID
	dead := s.crashAfter > 0 && s.writes >= s.crashAfter
	s.mu.Unlock()
	if dead {
		s.bury(ctx)
		return errCrashed
	}
	return s.Liveness.Beat(ctx, row, ttl)
}

func (s *faultStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Create(ctx, id, entries, h) })
}

func (s *faultStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	return s.write(ctx, id, func() error { return s.Records.Append(ctx, id, after, entries, h) })
}

// TestCrashAtEveryWriteRebuildsTheLastStep checks the Runtime's goal O1 on the
// reference workload: the instance dies after each write a task makes, in
// turn, and another instance must rebuild exactly what that write left, with a
// Context whose prefix hash matches it, and go on.
func TestCrashAtEveryWriteRebuildsTheLastStep(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, task := range reftasks.ReferenceTasks() {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			cleanMem := store.NewMemoryStore()
			clean := &faultStore{Records: cleanMem, Liveness: cleanMem, rec: true}
			if _, err := play(ctx, taskRunner(t, clean.store(), task, "clean"), task); err != nil {
				t.Fatalf("a clean play failed: %v", err)
			}
			if clean.writes < 3 {
				t.Fatalf("a play made %d writes", clean.writes)
			}
			t.Logf("%d writes, a crash after each", clean.writes)
			// Each write holds at most one more stored Message than the one
			// before (the answers repair adds are not stored): a Run is
			// written step by step, so a crash loses at most the step in
			// flight.
			for i := 1; i < len(clean.states); i++ {
				if grew := stored(clean.states[i]) - stored(clean.states[i-1]); grew > 1 {
					t.Fatalf("write %d added %d Messages at once", i+1, grew)
				}
			}
			if final, first := stored(clean.states[len(clean.states)-1]), stored(clean.states[0]); final-first < 2 {
				t.Fatalf("the play wrote %d Messages after the history", final-first)
			}
			for n := 1; n < clean.writes; n++ {
				backing := testkit.MemStore()
				dying := &faultStore{Records: backing.Records, Liveness: backing.Liveness, crashAfter: n}
				dyingRunner := taskRunner(t, dying.store(), task, "dying")
				id, err := play(ctx, dyingRunner, task)
				_ = dyingRunner.Close(ctx)
				// The last write only releases the Session. A crash after the
				// one before it loses nothing of the Run, so the Run completes.
				releaseOnly := n == clean.writes-1
				if id == "" || (err == nil && !releaseOnly) || (err != nil && releaseOnly) {
					t.Fatalf("crash after write %d: the play ended with %v", n, err)
				}

				// Another instance opens the Session: it holds what the
				// n-th write left, with every Tool call answered.
				rebuilt, err := store.Open(ctx, backing.Records, id)
				if err != nil {
					t.Fatalf("crash after write %d: %v", n, err)
				}
				if got, want := reftasks.Shape(rebuilt.Messages()), reftasks.Shape(clean.states[n-1]); got != want {
					t.Fatalf("crash after write %d rebuilt\n%s\nwant\n%s", n, got, want)
				}
				next := taskRunner(t, backing, task, "next")
				report, err := next.Inspect(ctx, id, host.InspectConfig{})
				if err != nil {
					t.Fatalf("crash after write %d: inspect: %v", n, err)
				}
				referenceStore := testkit.MemStore()
				reference := taskRunner(t, referenceStore, task, "reference")
				beforeID := plantRecord(t, referenceStore, task.Name, "", clean.states[n-1])
				expected, err := reference.Inspect(ctx, beforeID, host.InspectConfig{})
				_ = reference.Close(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if report.PrefixHash != expected.PrefixHash {
					t.Fatalf("crash after write %d: the rebuilt Context has prefix %s, the clean one %s", n, report.PrefixHash, expected.PrefixHash)
				}
				result, err := next.Run(ctx, host.RunRequest{SessionID: id, Prompt: task.Prompts[len(task.Prompts)-1]})
				_ = next.Close(ctx)
				if err != nil || result.Result.Status != core.RunStatusCompleted {
					t.Fatalf("crash after write %d: the next Run = %+v, %v", n, result.Result, err)
				}
			}
		})
	}
}

func TestEmbeddedCallerSeesARefusalAsNotRun(t *testing.T) {
	ctx := context.Background()

	t.Run("a draining instance", func(t *testing.T) {
		r, _ := newRig(t)
		id, _ := r.seed()
		if err := r.runner.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		res, err := r.runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hello"})
		if !models.NotRun(err) {
			t.Fatalf("Run on a draining instance = %v, want an error that says not run", err)
		}
		if !models.Retryable(err) || !models.IsCode(err, host.CodeDraining) {
			t.Fatalf("Run on a draining instance = %v, want draining and retryable", err)
		}
		if res.Result.Status != "" {
			t.Fatalf("a refused Run has the status %q, want none", res.Result.Status)
		}
	})

	t.Run("a Session that does not exist", func(t *testing.T) {
		r, _ := newRig(t)
		res, err := r.runner.Run(ctx, host.RunRequest{SessionID: "missing", Prompt: "hello"})
		if !models.IsCode(err, models.CodeNotFound) || !errors.Is(err, record.ErrNotFound) {
			t.Fatalf("Run on a missing Session = %v, want not_found", err)
		}
		if !models.NotRun(err) || models.Retryable(err) || res.Result.Status != "" {
			t.Fatalf("Run on a missing Session: not run %v, retryable %v, status %q", models.NotRun(err), models.Retryable(err), res.Result.Status)
		}
	})
}

func TestEmbeddedCallerSeesALostFinalWrite(t *testing.T) {
	// A clean play counts the Run's writes. The last releases the Session; the
	// one before it ends the Run.
	clean, cleanStore := newRig(t)
	cleanID, _ := clean.seed()
	cleanStore.reset(0)
	if _, err := clean.settled(host.RunRequest{SessionID: cleanID, Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	last := cleanStore.writes

	t.Run("the write that ends the Run fails", func(t *testing.T) {
		r, store := newRig(t)
		id, _ := r.seed()
		store.reset(last - 1)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "hello"})
		if res.Result.Status != core.RunStatusFailed {
			t.Fatalf("status = %q (err %v), want %q", res.Result.Status, err, core.RunStatusFailed)
		}
		if res.Result.Error == nil || !models.IsCode(res.Result.Error, models.CodeStoreFailure) {
			t.Fatalf("result error = %v, want store_failure", res.Result.Error)
		}
		if !errors.Is(err, host.ErrNotPersisted) {
			t.Fatalf("err = %v, want ErrNotPersisted", err)
		}
		if !models.Retryable(err) || models.NotRun(err) {
			t.Fatalf("a failed final write: retryable %v, not run %v, want retryable and not known to be not run", models.Retryable(err), models.NotRun(err))
		}
	})

	t.Run("only the release of the Session fails", func(t *testing.T) {
		r, store := newRig(t)
		id, _ := r.seed()
		store.reset(last)
		res, err := r.settled(host.RunRequest{SessionID: id, Prompt: "hello"})
		if err != nil || res.Result.Status != core.RunStatusCompleted || res.Result.Error != nil {
			t.Fatalf("a Run whose Events are all stored = %q, %v, %v, want completed without an error", res.Result.Status, res.Result.Error, err)
		}
		if res.FinalText == "" {
			t.Fatal("the reply is lost")
		}
	})
}
