package gotato

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
)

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
			result, err := session.Prompt(context.Background(), core.UserMessage("hi"))
			if result.Status != RunStatusFailed || !core.IsCode(err, core.CodeModelFailure) {
				t.Fatalf("result = %+v, err = %v", result, err)
			}
			if core.Retryable(err) != tc.want || result.Error.Retryable != tc.want {
				t.Errorf("Retryable = %v, want %v", core.Retryable(err), tc.want)
			}
			if core.NotRun(err) {
				t.Error("the Model was called: the request ran")
			}
		})
	}
}

func TestModelProtocolFailureFromTheModelKeepsItsCode(t *testing.T) {
	broken := &core.RuntimeError{Code: core.CodeModelProtocolFailure, Operation: "ModelStream", Message: "unknown finish reason"}
	session, err := NewSession(context.Background(), WithModel(failingModel{err: fmt.Errorf("model: %w", broken)}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	result, err := session.Prompt(context.Background(), core.UserMessage("hi"))
	if result.Status != RunStatusFailed || !core.IsCode(err, core.CodeModelProtocolFailure) {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

type failingModel struct{ err error }

func (m failingModel) Stream(context.Context, core.ModelRequest) (core.ModelStream, error) {
	return nil, m.err
}

// Config states nothing: no window, no retention, no sampling.
func (m failingModel) Config() core.ModelConfig { return core.ModelConfig{} }

func TestModelErrorThatSaysOverflowEndsTheRunWithContextOverflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want core.ErrorCode
	}{
		{"overflow", overflowError{overflow: true}, core.CodeContextOverflow},
		{"wrapped overflow", fmt.Errorf("model: %w", overflowError{overflow: true}), core.CodeContextOverflow},
		{"refused for another reason", overflowError{}, core.CodeModelFailure},
		{"plain failure", errors.New("boom"), core.CodeModelFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, err := NewSession(context.Background(), WithModel(failingModel{err: tc.err}))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = session.Close(context.Background()) }()
			result, err := session.Prompt(context.Background(), core.UserMessage("hi"))
			if err == nil || result.Status != RunStatusFailed || result.Error == nil || result.Error.Code != tc.want {
				t.Fatalf("result = %+v, err = %v; want %s with %s", result, err, RunStatusFailed, tc.want)
			}
			if !core.IsCode(err, tc.want) {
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
