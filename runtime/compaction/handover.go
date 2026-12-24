package compaction

import "github.com/jinhuang712/gotato/internal/hostlink"

// The calls that only the host makes are not part of the package's API: package
// compaction sets them in internal/hostlink.
func init() {
	hostlink.DescribeCompaction = describe
	hostlink.BoundCompactor = boundedBy
	hostlink.SameRecord = sameRecord
}
