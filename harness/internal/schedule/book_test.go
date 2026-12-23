package schedule

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A save writes through a temporary file of its own: what another writer has
// under the name saves once shared stays as it is and is in no one's way.
func TestScheduleFileSaveSharesNoTemporaryFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "data")
	path := filepath.Join(dir, File)
	book := Book{Path: path}
	put := func(id string) error {
		return book.Change(func(items Items) bool {
			clear(items)
			items[id] = &Entry{ID: id}
			return true
		})
	}
	if err := put("sched-first"); err != nil {
		t.Fatalf("save into a missing directory: %v", err)
	}
	other := path + ".tmp"
	if err := os.WriteFile(other, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := put("sched-second"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(other); err != nil || string(raw) != "half" {
		t.Errorf("the other writer's file holds %q, err=%v, want it untouched", raw, err)
	}
	if stored, err := book.Read(); err != nil || len(stored) != 1 || stored["sched-second"] == nil {
		t.Errorf("the file holds %+v, err=%v, want sched-second alone", stored, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != filePerm {
			t.Errorf("the file has mode %o, want %o", got, filePerm)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Errorf("the directory holds %v, want the file, its lock and the other writer's alone", entries)
	}
}

// A schedule that fell far behind moves on to its next time in one step, and
// one that comes once, or that cannot be read, is retired.
func TestAdvancePassesWhatWasMissed(t *testing.T) {
	t.Parallel()
	due := time.Date(2026, 1, 1, 0, 0, 0, 500, time.UTC)
	for _, tc := range []struct {
		kind, expr string
		now, want  time.Time
	}{
		{contract.ScheduleKindInterval, "1m", due, due.Add(time.Minute)},
		{contract.ScheduleKindInterval, "1m", due.Add(90 * time.Second), due.Add(2 * time.Minute)},
		{contract.ScheduleKindInterval, "1s", due.AddDate(10, 0, 0), due.AddDate(10, 0, 0).Add(time.Second)},
		{contract.ScheduleKindOnce, "1m", due, time.Time{}},
		{contract.ScheduleKindInterval, "soon", due, time.Time{}},
		{"never heard of", "1m", due, time.Time{}},
	} {
		entry := Entry{Kind: tc.kind, Expr: tc.expr, NextRunAt: due, Enabled: true}
		entry.Advance(tc.now)
		if !entry.NextRunAt.Equal(tc.want) || entry.Enabled == tc.want.IsZero() {
			t.Errorf("%s %s at %v: next %v, enabled %t, want %v", tc.kind, tc.expr, tc.now, entry.NextRunAt, entry.Enabled, tc.want)
		}
	}
}

// A step after one number counts from it to the end of the field, and after a
// range to the end of that.
func TestCronSteps(t *testing.T) {
	t.Parallel()
	for expr, want := range map[string]uint64{"50/5": 1<<50 | 1<<55, "5-5/2": 1 << 5, "1-6/2": 1<<1 | 1<<3 | 1<<5} {
		c, err := parseCron(expr + " * * * *")
		if err != nil || c.minute.bits != want {
			t.Errorf("%s names %b, err=%v, want %b", expr, c.minute.bits, err, want)
		}
	}
}
