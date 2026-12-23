package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file names every file and directory that the file stores make: what each
// is called, how a name is read back, and what of it a crash can leave behind.
// The layout of a FileStore is in its doc.

// dirMode is the mode of every directory the file stores make.
const dirMode = 0o755

// instancesDir holds the Liveness rows.
const instancesDir = ".instances"

// A name under one of these prefixes is of work in progress, or of work that a
// crash cut off. No Record is named so: an ID cannot start with ".".
const (
	// tmpPrefix is of a file that is written before it gets its name.
	tmpPrefix = ".tmp-"
	// creatingPrefix is of a Record's directory that Create is filling.
	creatingPrefix = ".creating-"
	// deletedPrefix is of a Record's directory that Delete is removing.
	deletedPrefix = ".deleted-"
)

// jsonSuffix ends the name of every file that holds a document.
const jsonSuffix = ".json"

// maxNameBytes is the longest file name, in bytes, a file store gives an ID
// (see nameOf): 200, so that the name with the suffixes the store adds stays
// under the 255 bytes a file name may have. It limits the ID's encoded form, so
// an ID of fewer than MaxIDBytes bytes is refused when each of its bytes needs
// 3 of name, as the bytes of CJK characters do (a character is 9 bytes of name,
// so 23 of them are too long). It is the file stores' own rule: another Store
// keeps those IDs.
const maxNameBytes = 200

// checkFileID is CheckID and the file stores' own rule.
func checkFileID(id string) error {
	if err := CheckID(id); err != nil {
		return err
	}
	return checkNameOf(id)
}

// checkNameOf refuses, as ErrInvalidID, a key whose file name would be longer
// than maxNameBytes.
func checkNameOf(key string) error {
	if len(nameOf(key)) > maxNameBytes {
		return fmt.Errorf("%w %q: its file name would be longer than %d bytes", ErrInvalidID, key, maxNameBytes)
	}
	return nil
}

// nameOf is the file name a store gives an ID, so that two IDs never share a
// name, on a file system that ignores case or Unicode form too. A lowercase
// letter, a digit and "._-" stand for themselves; an uppercase letter is "!"
// and its lowercase; any other byte is "%" and two uppercase hex digits. An ID
// of lowercase ASCII is its own name.
func nameOf(id string) string {
	var b strings.Builder
	for i := range len(id) {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
			b.WriteByte(c)
		case c >= 'A' && c <= 'Z':
			b.WriteByte('!')
			b.WriteByte(c + 'a' - 'A')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// idOf is the ID whose file name is name; ok is false for a name nameOf did not
// make. It reads name loosely and then asks nameOf, so the two cannot disagree
// and no two names are of one ID.
func idOf(name string) (id string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		switch rest := name[i+1:]; {
		case name[i] == '!' && len(rest) >= 1:
			b.WriteString(strings.ToUpper(rest[:1]))
			i++
		case name[i] == '%' && len(rest) >= 2:
			// A pair that is no hex number is 0, which nameOf writes otherwise.
			c, _ := strconv.ParseUint(rest[:2], 16, 8)
			b.WriteByte(byte(c))
			i += 2
		default:
			b.WriteByte(name[i])
		}
	}
	id = b.String()
	return id, nameOf(id) == name
}

// epochBytes is how much of the hash of an epoch its directory is named by. A
// Record's directory holds one epoch at a time, so the name only has to differ
// from those of the few Records that had the ID before.
const epochBytes = 8

// epochName is the name of the directory of a Record's epoch.
func epochName(epoch string) string {
	sum := sha256.Sum256([]byte(epoch))
	return hex.EncodeToString(sum[:epochBytes])
}

// writeNameDigits is the length of a write's name, which holds any position, so
// that the names sort as the positions do.
const writeNameDigits = 20

// writeName is the name of the file of the write that begins at first.
func writeName(first uint64) string { return fmt.Sprintf("%0*d%s", writeNameDigits, first, jsonSuffix) }

// firstOf is the position that the file of a write is named by; ok is false for
// any other file.
func firstOf(name string) (first uint64, ok bool) {
	base, ok := strings.CutSuffix(name, jsonSuffix)
	if !ok || len(base) != writeNameDigits {
		return 0, false
	}
	first, err := strconv.ParseUint(base, 10, 64)
	return first, err == nil
}

// leftoverAge is how old what a crash left behind must be, by its modification
// time, before a store removes it. Several processes can share one directory,
// and a live Create, Delete or write finishes in seconds, so a day is far longer
// than any of them, and a leftover costs little disk meanwhile.
const leftoverAge = 24 * time.Hour

// sweepDir removes the leftovers in dir whose names start with one of prefixes.
func sweepDir(dir string, prefixes ...string) {
	names, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	sweepEntries(dir, names, prefixes...)
}

// sweepEntries is sweepDir for a directory that was read already. It is best
// effort: another process may remove a leftover first, and what stays is taken
// the next time.
func sweepEntries(dir string, names []os.DirEntry, prefixes ...string) {
	for _, name := range names {
		if !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name.Name(), p) }) {
			continue
		}
		// [DATA-LOSS] a young one may be the live work of another process.
		if info, err := name.Info(); err != nil || time.Since(info.ModTime()) < leftoverAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, name.Name()))
	}
}
