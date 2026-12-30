package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
	"github.com/jinhuang712/gotato/models"
)

// A write through a link to a file that is not there yet makes that file, and
// the link stays.
func TestWriteThroughALinkToNoFileYet(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	link := filepath.Join(ws, "link.txt")
	if err := os.Symlink(filepath.Join("kept", "new.txt"), link); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "link.txt", Content: "new\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Metadata[contract.MetaCreated] != "true" || readFile(t, filepath.Join(ws, "kept", "new.txt")) != "new\n" {
		t.Errorf("metadata = %v, want a new file where the link leads", r.Metadata)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link became %v, %v", info.Mode(), err)
	}
}

// Without a shell a folder is refused in words that hold for each tool.
func TestAFolderIsNoFile(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	s.backend = backend{}
	want := ws + " is a directory."
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "."})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, want)
	r = view(t, s, picture.LimitsOf(0, 0), contract.ViewArgs{Path: "."})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, want)
}

// What a file is, its bytes say and not its name: an icon, which view cannot
// show, is not sent there, a text named like an image is read, and an image
// with no ending is not.
func TestReadTellsAnImageByItsBytes(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "favicon.ico"), "\x00\x00\x01\x00\x01\x00\x10\x10")
	writeFile(t, filepath.Join(ws, "words.png"), "words\n")
	writeImage(t, ws, "photo", picturetest.PNG(t, picturetest.Gradient(3, 2)))

	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "favicon.ico"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "is a binary file")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "words.png"})
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "words")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "photo"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "Look at it with the view tool.")
}

// A tool that holds a file in memory refuses one past its limit, and leaves it
// as it is. Read, which holds a window alone, reads it.
func TestAFileTooLargeToHoldIsRefused(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	big := filepath.Join(ws, "big.log")
	writeFile(t, big, "first\n")
	if err := os.Truncate(big, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	for id, args := range map[string]any{
		contract.ToolEdit:  contract.EditArgs{Path: "big.log", OldText: "first", NewText: "second"},
		contract.ToolWrite: contract.WriteArgs{Path: "big.log", Content: "more\n", Append: true},
	} {
		r := call(t, s, id, args)
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "it is 67108865 bytes, more than the 67108864")
	}
	if info, err := os.Stat(big); err != nil || info.Size() != maxFileBytes+1 {
		t.Errorf("the file has %v bytes, %v", info.Size(), err)
	}
	line := strings.Repeat("x", 63) + "\n"
	writeFile(t, big, strings.Repeat(line, maxFileBytes/len(line)+1))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "big.log", Limit: 1})
	wantStatus(t, r, models.ToolResultStatusOK)
}

// Whatever name a call has for a file, its result gives the one path that a
// command gives it too, and speaks of the file in the words of the call.
func TestAFileHasOnePathBehindEveryName(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	kept := realDir(t)
	for name, end := range map[string]string{"link": kept, "later": filepath.Join(kept, "later")} {
		if err := os.Symlink(end, filepath.Join(ws, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		id   string
		args any
		says string
		path string
	}{
		{contract.ToolWrite, contract.WriteArgs{Path: "link/new/a.txt", Content: "one\n"}, "Wrote link/new/a.txt", "new/a.txt"},
		{contract.ToolEdit, contract.EditArgs{Path: "link/new/a.txt", OldText: "one", NewText: "two"}, "Edited link/new/a.txt", "new/a.txt"},
		{contract.ToolRead, contract.ReadArgs{Path: "link/new/a.txt"}, "two", "new/a.txt"},
		{contract.ToolWrite, contract.WriteArgs{Path: "later", Content: "x\n"}, "Wrote later", "later"},
	} {
		r := call(t, s, c.id, c.args)
		wantStatus(t, r, models.ToolResultStatusOK)
		wantContains(t, r, c.says)
		if got, want := r.Metadata[contract.MetaPath], filepath.Join(kept, c.path); got != want {
			t.Errorf("%s %v: path = %q, want %q", c.id, c.args, got, want)
		}
	}
}
