package compaction

import "github.com/jinhuang712/gotato/internal/hostlink"

// The numbers in force are not part of the package's API: package compaction
// sets the call that reports them in internal/hostlink, for the host alone.
func init() {
	hostlink.DescribeCompaction = describe
}
