package host

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// ErrorCodes lists every code of errors.go: a code added there and not listed
// fails here, before a transport can miss it.
func TestErrorCodesListsEveryCodeOfTheService(t *testing.T) {
	t.Parallel()
	file, err := parser.ParseFile(token.NewFileSet(), "errors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []models.ErrorCode
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				t.Fatalf("spec = %T, want *ast.ValueSpec", spec)
			}
			for _, lit := range value.Values {
				basic, ok := lit.(*ast.BasicLit)
				if !ok {
					t.Fatalf("lit = %T, want *ast.BasicLit", lit)
				}
				text := basic.Value
				declared = append(declared, models.ErrorCode(text[1:len(text)-1]))
			}
		}
	}
	listed := ErrorCodes()
	if len(listed) != len(declared) {
		t.Fatalf("ErrorCodes lists %d codes, codes.go declares %d", len(listed), len(declared))
	}
	for _, code := range declared {
		if !slices.Contains(listed, code) {
			t.Errorf("ErrorCodes does not list %q", code)
		}
	}
	// A code is the host's or the core's, never both.
	for _, code := range listed {
		if slices.Contains(models.ErrorCodes(), code) {
			t.Errorf("%q is listed by the core and by the host", code)
		}
	}
}

// The service's codes keep the strings they had in the core, so no client sees
// a different code; and a Subscription's lost Events end with the same string
// as a stream that cannot resume.
func TestServiceCodesKeepTheirStrings(t *testing.T) {
	t.Parallel()
	for code, text := range map[models.ErrorCode]string{
		CodeNotWriter: "not_writer", CodeDraining: "draining", CodeOverloaded: "overloaded",
		CodeCannotResume: "cannot_resume", CodeAlreadyExists: "already_exists",
	} {
		if string(code) != text {
			t.Errorf("code %q, want %q", code, text)
		}
	}
	if !models.IsCode(core.ErrEventsLost, CodeCannotResume) {
		t.Errorf("core.ErrEventsLost has code %q, want %q", core.ErrEventsLost.Code, CodeCannotResume)
	}
}

// What the host's codes say about the request they refuse: the codes the
// core used to default.
func TestServiceCodesSayWhetherTheyRan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		code              models.ErrorCode
		notRun, retryable bool
	}{
		{CodeDraining, true, true},
		{CodeOverloaded, true, true},
		{CodeNotWriter, true, true},
		{CodeCannotResume, false, false},
		{CodeAlreadyExists, false, false},
	} {
		err := errorOf(tc.code, "x")
		if models.NotRun(err) != tc.notRun || models.Retryable(err) != tc.retryable {
			t.Errorf("%s: not run %v, retryable %v; want %v and %v", tc.code, models.NotRun(err), models.Retryable(err), tc.notRun, tc.retryable)
		}
	}
	for _, sentinel := range []error{ErrDraining, ErrOverloaded} {
		if !models.NotRun(sentinel) || !models.Retryable(sentinel) {
			t.Errorf("%v is not marked not run and retryable", sentinel)
		}
	}
	if err := notWriter(store.InstanceState{ID: "i-1", Address: "http://i-1:8080"}); !models.NotRun(err) || !models.Retryable(err) || !models.IsCode(err, CodeNotWriter) {
		t.Errorf("notWriter = %v", err)
	}
	// The core's ErrorOf knows none of them: they are neither, until the host says.
	if bare := models.ErrorOf(CodeDraining, "x"); bare.NotRun || bare.Retryable {
		t.Error("models.ErrorOf still defaults a code of the host")
	}
	if errors.Is(ErrDraining, ErrOverloaded) {
		t.Error("ErrDraining matches ErrOverloaded")
	}
}
