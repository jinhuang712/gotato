package schedule

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

func TestParseCronAndNextAfter(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 15, 8, 30, 45, 0, time.UTC) // Monday
	cases := []struct {
		expr string
		from time.Time
		want time.Time
	}{
		{"* * * * *", base, time.Date(2026, 6, 15, 8, 31, 0, 0, time.UTC)},
		{"*/15 * * * *", base, time.Date(2026, 6, 15, 8, 45, 0, 0, time.UTC)},
		{"0 9 * * 1-5", base, time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)},
		{"0 9 * * 1-5", time.Date(2026, 6, 19, 10, 0, 0, 0, time.UTC), time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC)},
		{"0 12 * * 7", base, time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)},
		{"0 12 * * 0", base, time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)},
		{"30 8 1,15 * *", time.Date(2026, 6, 15, 8, 30, 0, 0, time.UTC), time.Date(2026, 7, 1, 8, 30, 0, 0, time.UTC)},
		// DOM and DOW both constrained use standard Vixie OR semantics: Monday June 15 or DOM 20.
		{"0 10 20 * 1", base, time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)},
		{"0 10 20 * 1", time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC), time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		sched, err := parseCron(tc.expr)
		if err != nil {
			t.Fatalf("parseCron(%q): %v", tc.expr, err)
		}
		got, ok := sched.nextAfter(tc.from)
		if !ok {
			t.Fatalf("nextAfter(%q, %v) returned false", tc.expr, tc.from)
		}
		if !got.Equal(tc.want) {
			t.Errorf("expr %q from %v: got %v, want %v", tc.expr, tc.from, got, tc.want)
		}
	}
}

func TestParseCronErrors(t *testing.T) {
	t.Parallel()
	bad := []string{
		"",
		"* * * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * * 13 *",
		"* * * * 8",
		"*/0 * * * *",
		"10-5 * * * *",
		"abc * * * *",
	}
	for _, expr := range bad {
		if _, err := parseCron(expr); err == nil {
			t.Errorf("parseCron(%q) succeeded, want error", expr)
		}
	}
	impossible, err := parseCron("0 0 31 2 *")
	if err != nil {
		t.Fatalf("parseCron impossible date: %v", err)
	}
	if _, ok := impossible.nextAfter(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatal("Feb 31 matched a date")
	}
}

func TestCronNextAfterDSTFallBack(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	// 2026-11-01 01:30 EST (second occurrence after fall-back from EDT to EST).
	secondHalf := time.Date(2026, 11, 1, 1, 30, 0, 0, loc).Add(time.Hour)
	sched, err := parseCron("* * * * *")
	if err != nil {
		t.Fatalf("parseCron: %v", err)
	}
	next, ok := sched.nextAfter(secondHalf)
	if !ok || !next.After(secondHalf) {
		t.Fatalf("nextAfter(%v) = %v (%v), want strictly after input", secondHalf, next, ok)
	}
}

// The clocks that go forward skip an hour, in some zones the first of a day. The
// search passes it, and what falls in it comes the next day.
func TestCronNextAfterTheClocksGoForward(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		zone, expr string
		from, want string
	}{
		{"America/New_York", "0 12 * * *", "2026-03-08 00:30", "2026-03-08 12:00"},
		{"America/New_York", "30 2 * * *", "2026-03-08 00:30", "2026-03-09 02:30"},
		{"America/Sao_Paulo", "0 12 5 11 *", "2018-11-02 00:00", "2018-11-05 12:00"},
		{"Australia/Lord_Howe", "45 2 * * *", "2026-10-04 01:00", "2026-10-04 02:45"},
	} {
		t.Run(tc.zone+" "+tc.expr, func(t *testing.T) {
			t.Parallel()
			loc, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			from, want := localTime(t, tc.from, loc), localTime(t, tc.want, loc)
			sched, err := parseCron(tc.expr)
			if err != nil {
				t.Fatal(err)
			}
			answer := make(chan time.Time, 1)
			go func() {
				next, _ := sched.nextAfter(from)
				answer <- next
			}()
			select {
			case got := <-answer:
				if !got.Equal(want) {
					t.Errorf("next = %v, want %v", got, want)
				}
			case <-time.After(testkit.HangLimit):
				t.Fatal("the search does not end")
			}
		})
	}
}

// localTime reads a date and time as the clocks of loc show it.
func localTime(t *testing.T, value string, loc *time.Location) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", value, loc)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// The hour that the clocks repeat in autumn comes twice, and so does a schedule
// of a time in it.
func TestCronFiresTwiceInTheHourThatComesTwice(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	sched, err := parseCron("30 1 * * *")
	if err != nil {
		t.Fatal(err)
	}
	first, _ := sched.nextAfter(localTime(t, "2026-11-01 00:00", loc))
	second, _ := sched.nextAfter(first)
	third, _ := sched.nextAfter(second)
	if second.Sub(first) != time.Hour || third.Sub(second) != 24*time.Hour {
		t.Errorf("the schedule fires at %v, %v and %v", first, second, third)
	}
}
