package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// versionBytes is how many bytes of the program's hash name its version.
const versionBytes = 6

// ExecutableVersion names this build of the running program: the start of the
// hash of its own file. A Client that asks for it therefore reattaches only to
// a Daemon of its own build, and starts a new Daemon after an upgrade. It is
// "unknown" when the program's file cannot be read.
func ExecutableVersion() string {
	path, err := os.Executable()
	if err != nil {
		return "unknown"
	}
	file, err := os.Open(path)
	if err != nil {
		return "unknown"
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(hash.Sum(nil)[:versionBytes])
}
