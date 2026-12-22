//go:build windows

package rules

const oNoFollow = 0

func isSymlinkOpenErr(error) bool { return false }
