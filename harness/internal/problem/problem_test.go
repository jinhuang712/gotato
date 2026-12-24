package problem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

var errInvalid = models.ErrorOf(models.CodeInvalidArgument, "it is not valid")

// A problem says its path apart from its reason, which names it nowhere again,
// whatever words the errors around the reason put it in.
func TestAProblemSaysItsPathOnce(t *testing.T) {
	const path = "/a b/x: y.md"
	denied := &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
	for name, c := range map[string]struct {
		err  error
		want contract.Problem
	}{
		"a plain reason":            {errors.New("unclosed frontmatter"), contract.Problem{Path: path, Why: "unclosed frontmatter"}},
		"the file system":           {denied, contract.Problem{Path: path, Why: "permission denied"}},
		"the file system, wrapped":  {fmt.Errorf("read %s: %w", path, denied), contract.Problem{Path: path, Why: "permission denied"}},
		"a path within a root":      {&fs.PathError{Op: "openat", Path: "x.md", Err: fs.ErrPermission}, contract.Problem{Path: path, Why: "permission denied"}},
		"another file":              {&fs.PathError{Op: "open", Path: "/c", Err: fs.ErrPermission}, contract.Problem{Path: path, Why: "open /c: permission denied"}},
		"a link":                    {&os.LinkError{Op: "rename", Old: "/tmp", New: path, Err: fs.ErrExist}, contract.Problem{Path: path, Why: "file already exists"}},
		"words around a reason":     {fmt.Errorf("%s %w", path, FileError{path, errors.New("does not parse")}), contract.Problem{Path: path, Why: "does not parse"}},
		"a folder on the way":       {fmt.Errorf("/a b: %w", FileError{"/a b", denied}), contract.Problem{Path: "/a b", Why: "open /a b/x: y.md: permission denied"}},
		"a refusal of it":           {Refusal(errInvalid, path, errors.New("does not parse")), contract.Problem{Path: path, Why: "does not parse"}},
		"a reason that has a code":  {Refusal(errInvalid, path, models.ErrorOf(models.CodeInvalidArgument, "is a link")), contract.Problem{Path: path, Why: "is a link"}},
		"a refusal by a file error": {Refusal(errInvalid, path, denied), contract.Problem{Path: path, Why: "permission denied"}},
	} {
		if got := Of(path, c.err); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
	if got := Of("", errors.New("no list")); got.String() != "no list" {
		t.Errorf("a problem of no file reads %q", got)
	}
	if got := Of(path, denied).String(); got != path+": permission denied" {
		t.Errorf("a problem of a file reads %q", got)
	}
}

// A refusal names its file, and is its sentinel and its cause.
func TestARefusalNamesItsFile(t *testing.T) {
	cause := errors.New("does not parse")
	err := Refusal(errInvalid, "/a.md", cause)
	if err.Error() != "invalid_argument: /a.md: does not parse" || !errors.Is(err, errInvalid) || !errors.Is(err, cause) {
		t.Errorf("the refusal is %v", err)
	}
}
