package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// versionBytes is how many bytes of the program's hash name its version.
const versionBytes = 6

// ExecutableVersion names the build of this program that is on disk now: the
// start of the hash of the file it was started from. A Client asks for it each
// time it looks for a Daemon, so it finds one of its own build, and after an
// upgrade one of the new build, which is what it would start: a window that was
// open meanwhile then works with a newer Daemon. A Daemon asks once, as it
// starts. It is "unknown" when the program's file cannot be read.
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
