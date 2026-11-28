package docparse_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"runtime"
	"testing"

	"github.com/sillen102/simba/internal/docparse"
)

const pkgPath = "github.com/sillen102/simba/internal/docparse_test"

type valueRecv struct{}

func (valueRecv) Method() {}

type ptrRecv struct{}

func (*ptrRecv) Method() {}

type genericRecv[T any] struct{}

func (*genericRecv[T]) Method() {}

func plainFunc() {}

func genericFunc[T any]() {}

func runtimeName(fn any) string {
	return runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name()
}

func TestKeyFromRuntimeNameMatchesKey(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		fn   any
		recv string
		decl string
	}{
		{"plain function", plainFunc, "", "plainFunc"},
		{"generic function", genericFunc[int], "", "genericFunc"},
		{"value receiver", valueRecv{}.Method, "valueRecv", "Method"},
		{"pointer receiver", (&ptrRecv{}).Method, "ptrRecv", "Method"},
		{"generic receiver", (&genericRecv[int]{}).Method, "genericRecv", "Method"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := docparse.KeyFromRuntimeName(runtimeName(tc.fn))
			want := docparse.Key(pkgPath, tc.recv, tc.decl)
			if got != want {
				t.Errorf("runtime key %q != declaration key %q (runtime name %q)", got, want, runtimeName(tc.fn))
			}
			if recv := docparse.ReceiverFromRuntimeName(runtimeName(tc.fn)); recv != tc.recv {
				t.Errorf("receiver %q, want %q", recv, tc.recv)
			}
		})
	}
}

func TestKeyFromRuntimeNameClosure(t *testing.T) {
	t.Parallel()

	closure := func() {}
	if key := docparse.KeyFromRuntimeName(runtimeName(closure)); key != "" {
		t.Errorf("expected no key for closure, got %q", key)
	}
}

func TestKeyEscapesDotsInLastElement(t *testing.T) {
	t.Parallel()

	if got, want := docparse.Key("gopkg.in/yaml.v3", "", "Fn"), "gopkg.in/yaml%2ev3.Fn"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := docparse.KeyFromRuntimeName("gopkg.in/yaml%2ev3.(*T).Fn-fm"), "gopkg.in/yaml%2ev3.T.Fn"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

const src = `package p

// Handle creates a user.
// @Tag Users
// @StatusCode 201
func (s *Svc) Handle(ctx context.Context, req *Req) (*Resp, error) { return nil, nil }

// Handle plain.
func Handle(ctx context.Context, req *Req) (*Resp, error) {
	return &Resp{Status: http.StatusAccepted}, nil
}

func helper(a int) int { return a }
`

func TestFromFuncDecl(t *testing.T) {
	t.Parallel()

	file, err := parser.ParseFile(token.NewFileSet(), "p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}

	method := docparse.FindFuncDecl(file, "Svc", "Handle")
	info := docparse.FromFuncDecl(method)
	if info.StatusCode != 201 || len(info.Tags) != 1 || info.Tags[0] != "Users" || info.Description != "creates a user." {
		t.Errorf("unexpected method info: %+v", info)
	}

	plain := docparse.FindFuncDecl(file, "", "Handle")
	info = docparse.FromFuncDecl(plain)
	if info.StatusCode != 202 || info.Description != "plain." {
		t.Errorf("unexpected plain info: %+v", info)
	}

	for _, decl := range file.Decls {
		fd := decl.(*ast.FuncDecl)
		if want := fd.Name.Name == "Handle"; docparse.LooksLikeHandler(fd) != want {
			t.Errorf("LooksLikeHandler(%s) = %v, want %v", fd.Name.Name, !want, want)
		}
	}
}
