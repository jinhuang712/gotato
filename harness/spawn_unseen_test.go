package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// newSharingRig is newOwedRig for a store that other Instances use too, which is
// listed in pages.
func newSharingRig(t *testing.T, s store.Records, liveness store.Liveness) *rig {
	t.Helper()
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil },
		func(c *testConfig) { c.DataDir, c.Store = "", store.Store{Records: s, Liveness: liveness} })
	return r
}

// A helper that nobody here knows of is written to between two pages of a shared
// list, and is in neither. Its report is given all the same, with no Run of its
// parent.
func TestAnUnknownHelperThatMovesBetweenTwoPagesReports(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusCompleted)
	sessions.fillsAPage(t)
	sessions.onListed = func(nth int32) {
		if nth == 1 {
			sessions.renames(t, leftHelper)
		}
	}
	newSharingRig(t, sessions, sessions).hearsOnce()
}

// shortPages is a listedStore that gives two Sessions in a page, whatever is asked.
// With tied set, it says of the Sessions named there that all were written to at one
// time, and of the others that they were before.
type shortPages struct {
	*listedStore

	tied string
}

func (s shortPages) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	q.Limit = 2
	page, err := s.listedStore.List(ctx, q)
	for i := range page.Infos {
		switch info := &page.Infos[i]; {
		case s.tied == "":
		case strings.Contains(s.tied, info.ID):
			info.UpdatedAt = time.Unix(200, 0)
		default:
			info.UpdatedAt = time.Unix(100, 0)
		}
	}
	return page, err
}

// The pages of a list are read again only as far as they moved: the first one for a
// list that stands still, and none for a list of one page. Where more Sessions than
// a page holds were written to at one time, all of them are read again, once. A list
// that never stands still is given up with an error, and not taken for whole.
func TestAListIsReadAgainOnlyWhereItMoved(t *testing.T) {
	t.Parallel()
	names := []string{"a", "b", "c", "d", "e", "f"}
	for name, tc := range map[string]struct {
		stored int
		tied   string
		moves  func(nth int32) []string
		lists  int32
		fails  bool
	}{
		"one page":                 {stored: 2, lists: 1},
		"one that stands still":    {stored: 6, lists: 4},
		"all of one time":          {stored: 6, tied: "abcdef", lists: 6},
		"the head of one time":     {stored: 6, tied: "cdef", lists: 6},
		"one Session moves":        {stored: 6, lists: 6, moves: func(nth int32) []string { return map[int32][]string{1: {"a"}}[nth] }},
		"more moves than a page":   {stored: 6, lists: 6, moves: func(nth int32) []string { return map[int32][]string{1: {"a", "b", "c"}}[nth] }},
		"one that is never at one": {stored: 6, fails: true, moves: func(int32) []string { return names }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sessions := newListedStore()
			for _, id := range names[:tc.stored] {
				writes(t, seedIn(t, sessions, id, nil))
			}
			r := newSharingRig(t, shortPages{listedStore: sessions, tied: tc.tied}, sessions)
			r.lookedAround()
			before := sessions.listed.Load()
			sessions.onListed = func(nth int32) {
				if tc.moves != nil {
					for _, id := range tc.moves(nth - before) {
						sessions.renames(t, id)
					}
				}
			}
			found, failed := map[string]bool{}, error(nil)
			for info, err := range r.h.allSessions(t.Context()) {
				if err != nil {
					failed = err
					break
				}
				found[info.ID] = true
			}
			lists := sessions.listed.Load() - before
			if tc.fails {
				if failed == nil || lists > 100 {
					t.Errorf("the walk ended with %v after %d lists, want an error soon", failed, lists)
				}
				return
			}
			if failed != nil || len(found) != tc.stored || lists != tc.lists {
				t.Errorf("the walk found %d Sessions in %d lists, %v, want %d in %d", len(found), lists, failed, tc.stored, tc.lists)
			}
		})
	}
}

// A Daemon that was killed between two looks was never seen alive, and left its
// socket. Its helper reports once, and the socket that stays has nobody look at
// the Sessions again.
func TestTheHelperOfADaemonKilledUnseenReports(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	var left atomic.Pointer[string]
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil },
		func(c *testConfig) {
			sessions.use(c)
			c.Peers = func() []string {
				if socket := left.Load(); socket != nil {
					return []string{*socket}
				}
				return nil
			}
		})
	r.lookedAround()
	r.h.look(t.Context())
	sessions.leaves(t, core.RunStatusCompleted)
	socket := filepath.Join(t.TempDir(), "gone.sock")
	left.Store(&socket)
	testkit.Eventually(t, "the report", func() bool { return len(r.reported(leftParent)) > 0 })
	r.looksAtNoSessions(sessions)
	r.hearsOnce()
}

// looksAtNoSessions fails the test if each of the next looks at the other Daemons
// has the Sessions listed. The end of the Run that read a report may list them once
// more, when it comes before the end of the look that found the report.
func (r *rig) looksAtNoSessions(sessions *listedStore) {
	r.t.Helper()
	r.lookedAround()
	const looks = 10
	before := sessions.listed.Load()
	for range looks {
		r.h.look(r.t.Context())
	}
	r.lookedAround()
	if got := sessions.listed.Load() - before; got > 1 {
		r.t.Errorf("%d looks at the other Daemons listed the Sessions %d times", looks, got)
	}
}

// A Daemon that came and ended as it should between two looks leaves no trace but
// its own word that it is gone. Its helper reports here all the same, once, also
// while another Daemon stays.
func TestTheHelperOfADaemonThatCameAndWentUnseenReports(t *testing.T) {
	t.Parallel()
	for name, others := range map[string][]string{"alone": nil, "beside a third Daemon": {"third"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// A socket's path has a limit that t.TempDir passes.
			run, err := os.MkdirTemp("/tmp", "gu")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(run) })
			sessions := newListedStore()
			daemon := func(names ...string) *detachRig {
				sockets := make([]string, len(names))
				for i, name := range names {
					sockets[i] = filepath.Join(run, name)
				}
				return newDetachRig(t, func(c *testConfig) {
					sessions.use(c)
					c.Peers = func() []string { return sockets }
				})
			}
			for _, name := range others {
				serveOn(t, filepath.Join(run, name), &deskPeer{runs: "other", answer: runsNothing})
			}
			stays := daemon(append([]string{"unseen"}, others...)...)
			serveOn(t, filepath.Join(run, "stays"), stays.h.Handler())
			stays.lookedAround()

			unseen := daemon("stays")
			unseen.lookedAround()
			parent := unseen.create(t.TempDir()).ID
			child := unseen.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
			// The spawn returns once its Run is admitted, and one that never began has nothing to report.
			testkit.Eventually(t, "the helper's Run to be stored", func() bool {
				return slices.ContainsFunc(unseen.storedOf(child), func(e core.Event) bool { _, began := e.(core.RunStarted); return began })
			})
			unseen.closes()
			if got := stays.runsEnded(child, core.RunStatusCanceled); got != 1 {
				t.Fatalf("%d Runs of the helper were canceled, want its one", got)
			}
			stays.h.look(t.Context())
			testkit.Eventually(t, "the report", func() bool { return len(stays.reported(parent)) > 0 })
			stays.looksAtNoSessions(sessions)
			if got := stays.callbacks(parent); !slices.Equal(got, []string{child}) {
				t.Errorf("the parent read the reports of %q, want that of %s", got, child)
			}
		})
	}
}
