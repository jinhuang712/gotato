//go:build unix && !linux

package processgroup

import "time"

// waitGone waits until no process is left in the group pid leads. One that ended
// is not left for long, since the first process of the system waits for every
// orphan.
func waitGone(pid int) {
	for exists(pid) {
		time.Sleep(pollInterval)
	}
}
