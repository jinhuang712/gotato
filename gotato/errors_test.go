package gotato

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestErrorCodesListsEveryCode keeps ErrorCodes whole: a new constant of type
// ErrorCode that is not listed fails here, before a transport can miss it.
func TestErrorCodesListsEveryCode(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "errors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []ErrorCode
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
			if id, ok := value.Type.(*ast.Ident); !ok || id.Name != "ErrorCode" {
				continue
			}
			for _, lit := range value.Values {
				basic, ok := lit.(*ast.BasicLit)
				if !ok {
					t.Fatalf("lit = %T, want *ast.BasicLit", lit)
				}
				text := basic.Value
				declared = append(declared, ErrorCode(text[1:len(text)-1]))
			}
		}
	}
	listed := ErrorCodes()
	if len(listed) != len(declared) {
		t.Fatalf("ErrorCodes lists %d codes, errors.go declares %d", len(listed), len(declared))
	}
	for _, code := range declared {
		if !slices.Contains(listed, code) {
			t.Errorf("ErrorCodes does not list %q", code)
		}
	}
}

func TestErrorsSayWhetherTheyRanAndWhetherARetryMaySucceed(t *testing.T) {
	for _, tc := range []struct {
		code              ErrorCode
		notRun, retryable bool
	}{
		{CodeBusy, true, true},
		{CodeNotFound, true, false},
		{CodeSessionClosing, true, false},
		{CodeSessionClosed, true, false},
		{CodeStoreFailure, false, true},
		{CodeInvalidArgument, false, false},
		{CodeContextOverflow, false, false},
		{CodeModelFailure, false, false},
		{CodeConflict, false, false},
	} {
		t.Run(string(tc.code), func(t *testing.T) {
			err := fmt.Errorf("wrapped: %w", ErrorOf(tc.code, "x"))
			if got := NotRun(err); got != tc.notRun {
				t.Errorf("NotRun = %v, want %v", got, tc.notRun)
			}
			if got := Retryable(err); got != tc.retryable {
				t.Errorf("Retryable = %v, want %v", got, tc.retryable)
			}
			internal := runtimeError(tc.code, "Op", "x", nil)
			if internal.NotRun != tc.notRun || internal.Retryable != tc.retryable {
				t.Errorf("runtimeError = not run %v, retryable %v", internal.NotRun, internal.Retryable)
			}
		})
	}
	if NotRun(nil) || Retryable(nil) || NotRun(errors.New("plain")) || Retryable(errors.New("plain")) {
		t.Error("nil and plain errors say neither")
	}
	// A joined error answers for the first RuntimeError in it.
	if joined := errors.Join(ErrorOf(CodeBusy, "x"), errors.New("y")); !NotRun(joined) {
		t.Error("a joined error hides its RuntimeError")
	}
}

type transientError struct{ transient bool }

func (e transientError) Error() string   { return "provider: slow down" }
func (e transientError) Retryable() bool { return e.transient }

func TestModelFailureIsRetryableWhenTheModelSaysSo(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"rate limit", transientError{true}, true},
		{"wrapped rate limit", fmt.Errorf("model: %w", transientError{true}), true},
		{"refused for good", transientError{false}, false},
		{"plain failure", errors.New("boom"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, err := NewSession(context.Background(), WithModel(failingModel{err: tc.err}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), UserMessage("hi"))
			if result.Status != RunStatusFailed || !IsCode(err, CodeModelFailure) {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if Retryable(err) != tc.want || result.Error.Retryable != tc.want {
				t.Errorf("Retryable = %v, want %v", Retryable(err), tc.want)
			}
			if NotRun(err) {
				t.Error("the Model was called: the request ran")
			}
		})
	}
}

func TestModelProtocolFailureFromTheModelKeepsItsCode(t *testing.T) {
	broken := &RuntimeError{Code: CodeModelProtocolFailure, Operation: "ModelStream", Message: "unknown finish reason"}
	session, err := NewSession(context.Background(), WithModel(failingModel{err: fmt.Errorf("model: %w", broken)}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(context.Background(), UserMessage("hi"))
	if result.Status != RunStatusFailed || !IsCode(err, CodeModelProtocolFailure) {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestRuntimeErrorTypedNilTargetsDoNotPanic(t *testing.T) {
	var typedNil *RuntimeError
	if errors.Is(ErrorOf(CodeBusy, "x"), typedNil) {
		t.Fatal("a typed-nil target matched")
	}
	if IsCode(typedNil, CodeBusy) {
		t.Fatal("a typed-nil error reported a code")
	}
}

func TestRuntimeErrorIsMatchesASentinelByIdentity(t *testing.T) {
	base := ErrorOf(CodeBusy, "service: session has a run in flight")
	other := ErrorOf(CodeBusy, "different message")
	if errors.Is(other, base) {
		t.Fatal("errors.Is matched a sentinel by its code")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", base), base) {
		t.Fatal("errors.Is did not match a wrapped sentinel")
	}
	variant := ErrorOf(CodeBusy, "a variant")
	variant.Cause = base
	if !errors.Is(variant, base) {
		t.Fatal("errors.Is did not match an error that wraps the sentinel")
	}
	if !IsCode(other, CodeBusy) || IsCode(other, CodeInvalidState) {
		t.Fatal("IsCode does not match by code")
	}
	// A target with no Message is a bare code.
	if !errors.Is(other, &RuntimeError{Code: CodeBusy}) || errors.Is(other, &RuntimeError{Code: CodeNotFound}) {
		t.Fatal("a code-only target does not match by code")
	}
}

type failingModel struct{ err error }

func (m failingModel) Stream(context.Context, ModelRequest) (ModelStream, error) { return nil, m.err }

// Config states nothing: no window, no retention, no sampling.
func (m failingModel) Config() ModelConfig { return ModelConfig{} }

func TestModelErrorThatSaysOverflowEndsTheRunWithContextOverflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want ErrorCode
	}{
		{"overflow", overflowError{overflow: true}, CodeContextOverflow},
		{"wrapped overflow", fmt.Errorf("model: %w", overflowError{overflow: true}), CodeContextOverflow},
		{"refused for another reason", overflowError{}, CodeModelFailure},
		{"plain failure", errors.New("boom"), CodeModelFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, err := NewSession(context.Background(), WithModel(failingModel{err: tc.err}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), UserMessage("hi"))
			if err == nil || result.Status != RunStatusFailed || result.Error == nil || result.Error.Code != tc.want {
				t.Fatalf("result = %+v, err = %v; want %s with %s", result, err, RunStatusFailed, tc.want)
			}
			if !IsCode(err, tc.want) {
				t.Fatalf("err = %v, want code %s", err, tc.want)
			}
		})
	}
}

// errorsFile is the one file of a package that declares its sentinel errors
// and its error codes.
const errorsFile = "errors.go"

// Every sentinel error and every error code is declared in its package's
// errors.go, so the failures a caller can tell apart are in one place per
// package.
func TestErrorsAreDeclaredInOneFile(t *testing.T) {
	root := moduleRoot(t)
	found := 0
	for _, pkg := range extensionPackages {
		paths, err := filepath.Glob(filepath.Join(root, pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range errorNames(file) {
				found++
				if base := filepath.Base(path); base != errorsFile {
					t.Errorf("%s.%s is declared in %s: move it to %s/%s", pkg, name, base, pkg, errorsFile)
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("no sentinel error or code was found: the check reads nothing")
	}
}

// errorNames returns the exported sentinel errors of file, which are the
// variables named Err…, and its exported constants of type ErrorCode.
func errorNames(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range value.Names {
				if name.IsExported() && isErrorName(gen.Tok, name.Name, value.Type) {
					out = append(out, name.Name)
				}
			}
		}
	}
	return out
}

// isErrorName reports whether a declared value is a sentinel error (a variable
// named Err…) or an error code (a constant of type ErrorCode).
func isErrorName(tok token.Token, name string, typ ast.Expr) bool {
	if tok == token.VAR {
		return strings.HasPrefix(name, "Err")
	}
	switch e := typ.(type) {
	case *ast.Ident:
		return e.Name == "ErrorCode"
	case *ast.SelectorExpr:
		return e.Sel.Name == "ErrorCode"
	}
	return false
}
