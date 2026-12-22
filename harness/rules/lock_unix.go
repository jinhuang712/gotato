//go:build !windows

package rules

import (
	"errors"
	"syscall"
)

const oNoFollow = syscall.O_NOFOLLOW

func isSymlinkOpenErr(err error) bool {
	return errors.Is(err, syscall.ELOOP)
}
