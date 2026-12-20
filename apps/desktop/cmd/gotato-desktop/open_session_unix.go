//go:build unix

package main

import "syscall"

func desktopProcess() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
