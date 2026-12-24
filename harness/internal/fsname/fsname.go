// Package fsname maps arbitrary Session IDs to injective, case- and
// Unicode-safe directory names within POSIX filename limits, and says which
// ending of a file's name tells its type.
package fsname

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// EndingPattern is what an ending that tells a file's type looks like.
const EndingPattern = `\.[A-Za-z0-9]{1,8}`

var ending = regexp.MustCompile(`^` + EndingPattern + `$`)

// Ending is the ending of a file's name or path when it has the form of one that
// tells a type, such as ".md", and else "". The end of a number, such as ".5",
// has that form too.
//
// [SECURITY] an address or a name a site gives names a file by it, so it holds letters and digits alone.
func Ending(name string) string {
	if own := path.Ext(name); ending.MatchString(own) {
		return own
	}
	return ""
}

// MaxEncodedBytes caps encoded directory names well below POSIX NAME_MAX (255).
const MaxEncodedBytes = 200

// Encode maps id injectively to a single directory name safe on
// case-insensitive and Unicode-normalizing filesystems. Lowercase ASCII
// [a-z0-9._-] stays verbatim; uppercase ASCII becomes "!" + lowercase; all
// other bytes become "%XX". Overlong names are capped with a "~" + SHA-256
// suffix ("~" is percent-encoded in short names, so capped names never collide
// with uncapped ones). An id of dots alone, or none, gives a name that is no
// directory of its own, so the caller refuses "", "." and ".." before.
func Encode(id string) string {
	var b strings.Builder
	for _, c := range []byte(id) {
		appendEncoded(&b, c)
	}
	encoded := b.String()
	if len(encoded) <= MaxEncodedBytes {
		return encoded
	}
	sum := sha256.Sum256([]byte(id))
	return encoded[:160] + "~" + hex.EncodeToString(sum[:16])
}

func appendEncoded(b *strings.Builder, c byte) {
	if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
		b.WriteByte(c)
		return
	}
	if c >= 'A' && c <= 'Z' {
		b.WriteByte('!')
		b.WriteByte(c + ('a' - 'A'))
		return
	}
	fmt.Fprintf(b, "%%%02X", c)
}
