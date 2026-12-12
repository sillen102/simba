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

func TestInfoIsZero(t *testing.T) {
	t.Parallel()

	if !(docparse.Info{}).IsZero() {
		t.Error("empty Info should be zero")
	}

	for name, info := range map[string]docparse.Info{
		"ID":          {ID: "x"},
		"Tags":        {Tags: []string{"x"}},
		"Summary":     {Summary: "x"},
		"Description": {Description: "x"},
		"StatusCode":  {StatusCode: 200},
		"Deprecated":  {Deprecated: true},
		"Errors":      {Errors: []docparse.Error{{Code: 400}}},
	} {
		if info.IsZero() {
			t.Errorf("Info with %s set should not be zero", name)
		}
	}
}

func TestParseCommentTags(t *testing.T) {
	t.Parallel()

	got := docparse.ParseCommentTags(`
@ID create-user
@Tag Users
@Tag Admin
@Summary Create a user
@Description First line
second line
@StatusCode abc
@StatusCode 201
@Deprecated
@Error 400 Bad input here
@Error 409
@Error x Not a number
@Error 404 Not found
after error
@Other
@Description
desc again
@Other
after other
`)

	want := docparse.Info{
		ID:          "create-user",
		Tags:        []string{"Users", "Admin"},
		Summary:     "Create a user",
		Description: "First line\nsecond line\ndesc again\n@Other\nafter other",
		StatusCode:  201,
		Deprecated:  true,
		Errors:      []docparse.Error{{Code: 400, Message: "Bad input here"}, {Code: 404, Message: "Not found"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestStripTags(t *testing.T) {
	t.Parallel()

	if got := docparse.StripTags("Handle does it.\n@Tag x\nMore.", "Handle"); got != "does it.\nMore." {
		t.Errorf("got %q", got)
	}
	if got := docparse.StripTags("Other text", "Handle"); got != "Other text" {
		t.Errorf("got %q", got)
	}
}

func parseFunc(t *testing.T, body string) *ast.FuncDecl {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), "f.go", "package p\nfunc F() any {\n"+body+"\n}", 0)
	if err != nil {
		t.Fatal(err)
	}

	return file.Decls[0].(*ast.FuncDecl)
}

func TestFindStatus(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		body string
		want int
	}{
		{"int literal", "return &R{Status: 201}", 201},
		{"http constant", "return &R{Status: http.StatusCreated}", 201},
		{"first return wins", "if x { return &R{Status: 204} }\nreturn &R{Status: 201}", 204},
		{"skips non-status fields", "return &R{Body: 1, Status: 202}", 202},
		{"skips other results", "return nil, R{Status: 1}, &x, &R{1}, &R{Status: 203}", 203},
		{"string literal", `return &R{Status: "201"}`, 0},
		{"unknown constant", "return &R{Status: http.Nope}", 0},
		{"other package", "return &R{Status: other.StatusCreated}", 0},
		{"non-selector value", "return &R{Status: code}", 0},
		{"selector on call", "return &R{Status: f().StatusOK}", 0},
		{"bare return", "return", 0},
		{"no return", "", 0},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := docparse.FindStatus(parseFunc(t, tc.body)); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}

	if docparse.FindStatus(nil) != 0 || docparse.FindStatus(&ast.FuncDecl{}) != 0 {
		t.Error("expected 0 for nil func or body")
	}
}

func TestFromFuncDeclNil(t *testing.T) {
	t.Parallel()

	if !docparse.FromFuncDecl(nil).IsZero() || docparse.FindFuncDecl(nil, "", "F") != nil {
		t.Error("expected empty results for nil input")
	}
}

func TestRuntimeNameEdgeCases(t *testing.T) {
	t.Parallel()

	// Package main has no slash in its path.
	if got := docparse.ReceiverFromRuntimeName("main.(*Svc).Handle-fm"); got != "Svc" {
		t.Errorf("receiver %q, want Svc", got)
	}
	if got := docparse.ReceiverFromRuntimeName("main.Handle"); got != "" {
		t.Errorf("receiver %q, want empty", got)
	}
	if got := docparse.ReceiverFromRuntimeName("nodot"); got != "" {
		t.Errorf("receiver %q, want empty", got)
	}
	if got := docparse.KeyFromRuntimeName("nodot"); got != "" {
		t.Errorf("key %q, want empty", got)
	}
	if got := docparse.KeyFromRuntimeName(".Fn"); got != ".Fn" {
		t.Errorf("key %q, want .Fn", got)
	}
	if got := docparse.KeyFromRuntimeName("p.a.b.c"); got != "" {
		t.Errorf("key %q, want empty", got)
	}
	if got := docparse.KeyFromRuntimeName("p.T.funcy"); got != "p.T.funcy" {
		t.Errorf("key %q, want p.T.funcy", got)
	}
	if got := docparse.KeyFromRuntimeName("p.Fn.gowrap2"); got != "" {
		t.Errorf("key %q, want empty", got)
	}
	if got := docparse.Key("main", "T", "Fn"); got != "main.T.Fn" {
		t.Errorf("key %q", got)
	}
}
