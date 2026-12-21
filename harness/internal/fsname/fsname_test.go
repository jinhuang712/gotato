package fsname

import (
	"strings"
	"testing"
)

func TestEncodePreservesLowerASCIIAndSeparatesCaseAndUnicode(t *testing.T) {
	if got := Encode("abc-123_0.x"); got != "abc-123_0.x" {
		t.Fatalf("lowercase ASCII changed: %q", got)
	}
	if Encode("Project") == Encode("project") {
		t.Fatalf("case collision: %q", Encode("Project"))
	}
	if Encode("caf\u00e9") == Encode("cafe\u0301") {
		t.Fatalf("Unicode NFC/NFD collision: %q", Encode("caf\u00e9"))
	}
	longA := strings.Repeat("A", 150)
	longB := strings.Repeat("A", 149) + "B"
	encA, encB := Encode(longA), Encode(longB)
	if len(encA) > MaxEncodedBytes || len(encB) > MaxEncodedBytes || encA == encB {
		t.Fatalf("long IDs: len=(%d,%d) equal=%t", len(encA), len(encB), encA == encB)
	}
}
