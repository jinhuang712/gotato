package processgroup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// procDir is where Linux tells of every process, in a folder named by its ID.
const procDir = "/proc"

// looksToEnd is how many looks in a row have to find a group ended.
//
// [CONCURRENCY] a process that starts another and ends while the group is read can hide it from that look, and not from the next.
const looksToEnd = 2

// waitGone waits until no process of the group pid leads runs. One that ended
// does not count, also when nobody waited for it: the first process of a
// container is often no init, and leaves every orphan there for good.
//
// [LIMITATION] a program whose first thread ended before the others counts as ended.
func waitGone(pid int) {
	group := strconv.Itoa(pid)
	runner, looks := "", 0
	for exists(pid) {
		// One that runs is enough to know, so the others are read only once it ended.
		if in, ended := groupOf(runner); in != group || ended {
			if runner, ended = look(group); !ended {
				looks = 0
			} else if looks++; looks == looksToEnd {
				return
			}
		}
		time.Sleep(pollInterval)
	}
}

// look returns a process of group that runs. When it finds none, it reports
// whether it found any that ended: one that it cannot see may run.
func look(group string) (runner string, ended bool) {
	processes, _ := os.ReadDir(procDir)
	for _, p := range processes {
		in, over := groupOf(p.Name())
		if in != group {
			continue
		}
		if !over {
			return p.Name(), false
		}
		ended = true
	}
	return "", ended
}

// groupOf returns the group of the process pid, and whether that process ended
// and only waits to be waited for. The group is empty when there is no such
// process.
func groupOf(pid string) (group string, ended bool) {
	stat, _ := os.ReadFile(filepath.Join(procDir, pid, "stat"))
	// The name of the program stands in parentheses and may hold anything, so what follows it is found from the end.
	name := bytes.LastIndexByte(stat, ')')
	var state string
	var parent int
	if _, err := fmt.Fscan(bytes.NewReader(stat[name+1:]), &state, &parent, &group); name < 0 || err != nil {
		return "", false
	}
	return group, state == "Z" || state == "X"
}
