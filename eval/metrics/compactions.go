package metrics

import "github.com/jinhuang712/gotato/eval/trace"

// msPerSecond converts milliseconds to seconds.
const msPerSecond = 1000

// compactions counts the trial's compactions that closed a Segment, merges
// those that merged the oldest Segments into one, and failed those that failed,
// but for the canceled ones.
func compactions(marks []trace.Mark) (closed, merges, failed int) {
	for _, m := range marks {
		switch {
		case m.FailedCompaction():
			failed++
		case m.Kind == trace.MarkCompaction && m.Merged > 0:
			merges++
		case m.Kind == trace.MarkCompaction:
			closed++
		}
	}
	return closed, merges, failed
}

// compactionSeconds is the total wall seconds spent in compactions, those that
// failed among them but not the canceled ones. It is absent when none reports
// how long it took.
func compactionSeconds(marks []trace.Mark) *float64 {
	total, seen := 0.0, false
	for _, m := range marks {
		if m.DurationMS != nil && (m.Kind == trace.MarkCompaction || m.FailedCompaction()) {
			total += *m.DurationMS
			seen = true
		}
	}
	if !seen {
		return nil
	}
	return new(total / msPerSecond)
}

// CompactionTokensRemoved sums the signed changes in estimated message
// tokens at closes and merges. It is absent when one of them says no sizes.
func CompactionTokensRemoved(marks []trace.Mark) *int {
	total, measured := 0, false
	for _, m := range marks {
		if m.Kind != trace.MarkCompaction {
			continue
		}
		if m.TokensBefore == 0 {
			return nil
		}
		total += m.TokensBefore - m.TokensAfter
		measured = true
	}
	if !measured {
		return nil
	}
	return &total
}

// FailedRecaps counts the Segments that a compaction closed without the Recap it
// asked for. The compaction itself went through, so no other reading says that
// the next request holds less of the work than it could.
func FailedRecaps(marks []trace.Mark) int {
	n := 0
	for _, m := range marks {
		if m.Kind == trace.MarkCompaction && m.RecapError != "" {
			n++
		}
	}
	return n
}

// compactedSteps is the steps with a compaction mark between their two
// requests.
func compactedSteps(marks []trace.Mark) map[int]bool {
	steps := map[int]bool{}
	for _, m := range marks {
		if m.Kind == trace.MarkCompaction {
			steps[m.Before] = true
		}
	}
	return steps
}
