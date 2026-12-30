package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// versionBytes is how many bytes of the hash of a build name its version.
const versionBytes = 6

// unknownVersion is the version of a program whose file cannot be read.
const unknownVersion = "unknown"

// buildIDWithin is how far into a program's file its build ID is looked for:
// the Go linker puts it in front of the code, and its own reader looks as far.
const buildIDWithin = 32 << 10

// buildIDStart and buildIDEnd stand on both sides of a build ID.
const (
	buildIDStart = "\xff Go build ID: \""
	buildIDEnd   = "\"\n \xff"
)

// ExecutableVersion names the build of this program that is on disk now, by
// the start of a hash of what its file says of the build. A Client asks for it
// each time it looks for a Daemon, so it finds one of its own build, and after an
// upgrade one of the new build, which is what it would start: a window that was
// open meanwhile then works with a newer Daemon. A Daemon asks once, as it
// starts. It is "unknown" when the program's file cannot be read.
func ExecutableVersion() string {
	path, err := os.Executable()
	if err != nil {
		return unknownVersion
	}
	file, err := os.Open(path)
	if err != nil {
		return unknownVersion
	}
	defer func() { _ = file.Close() }()
	return versionOf(file)
}

// versionOf names the build in program. The build ID, which the Go toolchain
// makes from the content of the whole program, tells it from any other, so the
// tens of megabytes behind it are read only where there is none: in an ELF
// file, which keeps it elsewhere, and in a program linked without one.
func versionOf(program io.Reader) string {
	head := make([]byte, buildIDWithin)
	n, err := io.ReadFull(program, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return unknownVersion
	}
	head = head[:n]
	hash := sha256.New()
	if id := buildID(head); id != nil {
		hash.Write(id)
	} else {
		hash.Write(head)
		if _, err := io.Copy(hash, program); err != nil {
			return unknownVersion
		}
	}
	return hex.EncodeToString(hash.Sum(nil)[:versionBytes])
}

// buildID is the build ID in the first bytes of a program's file, or nil.
func buildID(head []byte) []byte {
	_, after, _ := bytes.Cut(head, []byte(buildIDStart))
	id, _, whole := bytes.Cut(after, []byte(buildIDEnd))
	if !whole || len(id) == 0 {
		return nil
	}
	return id
}
