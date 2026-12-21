package harness

import (
	"testing"
	"time"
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
		t.Fatalf("Feb 31 matched a date")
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
