package client

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// sessionOf is the session of the process pid, 0 for this one, read from
// /proc, since Linux's syscall has no Getsid.
func sessionOf(pid int) (int, error) {
	if pid == 0 {
		pid = os.Getpid()
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	// After the name in parentheses come the state, the parent, the group and the session.
	_, rest, ok := strings.Cut(string(stat), ") ")
	fields := strings.Fields(rest)
	if !ok || len(fields) < 4 {
		return 0, fmt.Errorf("an unread stat of %d: %q", pid, stat)
	}
	return strconv.Atoi(fields[3])
}
