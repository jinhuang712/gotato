//go:build !unix

package client

import "syscall"

// detached starts a process as it is where sessions do not exist.
func detached() *syscall.SysProcAttr {
	return nil
}
