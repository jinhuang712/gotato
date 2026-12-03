//go:build unix && !linux

package client

import "syscall"

// sessionOf is the session of the process pid, 0 for this one.
func sessionOf(pid int) (int, error) { return syscall.Getsid(pid) }
