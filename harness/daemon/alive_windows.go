//go:build windows

package daemon

import "syscall"

// stillActive is the exit code Windows reports for a process that has not
// exited.
const stillActive = 259

// alive reports whether a process of pid runs: Windows sends no signal 0, so
// it asks for the process's exit code.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}
