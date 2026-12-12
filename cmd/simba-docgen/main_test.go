package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sillen102/simba/internal/docparse"
)

const handlerSrc = `package main

import "context"

type Req struct{}
type Resp struct{ Status int }

// Handle creates a thing.
// @Tag Things
func Handle(ctx context.Context, req *Req) (*Resp, error) { return &Resp{Status: 201}, nil }

func undocumented(ctx context.Context, req *Req) (*Resp, error) { return nil, nil }

// helper is documented but is no handler.
func helper(a int) int { return a }
`

const svcSrc = `package svc

import "context"

type Svc struct{}

// @Summary Get it
func (s *Svc) Get(ctx context.Context, req any) (any, error) { return nil, nil }
`

// setupModule creates a module in a temp dir, changes into it and returns its path.
func setupModule(t *testing.T, module string, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	files["go.mod"] = "module " + module + "\n\ngo 1.27\n"
	for name, content := range files {
		writeFile(t, filepath.Join(dir, name), content)
	}
	t.Setenv("GOWORK", "off")
	t.Chdir(dir)

	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runCmd(t *testing.T, args ...string) (int, string) {
	t.Helper()

	var stderr bytes.Buffer
	code := run(args, &stderr)

	return code, stderr.String()
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestRunGenerateCheckAndRemove(t *testing.T) {
	dir := setupModule(t, "example.com/m", map[string]string{
		"main.go":    handlerSrc,
		"svc/svc.go": svcSrc,
		"empty/e.go": "package empty\n",
	})
	mainGen := filepath.Join(dir, "simba_docs_gen.go")
	svcGen := filepath.Join(dir, "svc", "simba_docs_gen.go")

	// Out of date before the first run.
	code, stderr := runCmd(t, "-check")
	if code != 1 {
		t.Fatalf("check before generate: exit %d, stderr %q", code, stderr)
	}
	want := "simba-docgen: out of date: " + mainGen + "\nsimba-docgen: out of date: " + svcGen +
		"\nsimba-docgen: run simba-docgen to update\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if exists(mainGen) || exists(svcGen) {
		t.Fatal("check mode wrote files")
	}

	// Generate (default pattern ./...).
	if code, stderr = runCmd(t); code != 0 || stderr != "" {
		t.Fatalf("generate: exit %d, stderr %q", code, stderr)
	}
	mainOut := readFile(t, mainGen)
	if !strings.Contains(mainOut, `"main.Handle": {`) || !strings.Contains(mainOut, `Tags:        []string{"Things"}`) ||
		!strings.Contains(mainOut, "StatusCode:  201") {
		t.Errorf("unexpected main output:\n%s", mainOut)
	}
	if strings.Contains(mainOut, "undocumented") || strings.Contains(mainOut, "helper") {
		t.Errorf("non-documented or non-handler function in output:\n%s", mainOut)
	}
	if !strings.Contains(readFile(t, svcGen), `"example.com/m/svc.Svc.Get": {`) {
		t.Errorf("unexpected svc output:\n%s", readFile(t, svcGen))
	}
	if exists(filepath.Join(dir, "empty", "simba_docs_gen.go")) {
		t.Error("generated file for package without docs")
	}

	// Up to date now; regenerating changes nothing.
	if code, stderr = runCmd(t, "-check"); code != 0 || stderr != "" {
		t.Fatalf("check after generate: exit %d, stderr %q", code, stderr)
	}
	info, _ := os.Stat(mainGen)
	if code, _ = runCmd(t); code != 0 {
		t.Fatalf("regenerate: exit %d", code)
	}
	if info2, _ := os.Stat(mainGen); !info2.ModTime().Equal(info.ModTime()) {
		t.Error("up-to-date file was rewritten")
	}

	// Remove the docs from svc: the stale file is reported, then removed.
	writeFile(t, filepath.Join(dir, "svc", "svc.go"), "package svc\n")
	if code, stderr = runCmd(t, "-check", "./svc"); code != 1 || !strings.Contains(stderr, "out of date: "+svcGen) {
		t.Fatalf("check stale: exit %d, stderr %q", code, stderr)
	}
	if !exists(svcGen) {
		t.Fatal("check mode removed file")
	}
	if code, _ = runCmd(t, "./svc"); code != 0 || exists(svcGen) {
		t.Fatalf("stale file not removed: exit %d", code)
	}
}

func TestRunCustomOutputName(t *testing.T) {
	dir := setupModule(t, "example.com/m", map[string]string{"main.go": handlerSrc})

	if code, stderr := runCmd(t, "-o", "docs_gen.go", "."); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !exists(filepath.Join(dir, "docs_gen.go")) || exists(filepath.Join(dir, "simba_docs_gen.go")) {
		t.Fatal("output name not honoured")
	}
	if code, stderr := runCmd(t, "-o", "docs_gen.go", "-check", "."); code != 0 {
		t.Fatalf("check: exit %d, stderr %q", code, stderr)
	}
}

func TestRunKeepsForeignFile(t *testing.T) {
	dir := setupModule(t, "example.com/m", map[string]string{
		"main.go":                 handlerSrc,
		"simba_docs_gen.go":       "package main\n",
		"empty/e.go":              "package empty\n",
		"empty/simba_docs_gen.go": "package empty\n",
	})

	code, stderr := runCmd(t, ".")
	want := "simba-docgen: " + filepath.Join(dir, "simba_docs_gen.go") + " exists and was not generated by simba-docgen\n"
	if code != 2 || stderr != want {
		t.Errorf("exit %d, stderr %q, want 2 and %q", code, stderr, want)
	}

	if code, stderr = runCmd(t, "./empty"); code != 0 || !exists(filepath.Join(dir, "empty", "simba_docs_gen.go")) {
		t.Errorf("foreign file in package without docs: exit %d, stderr %q", code, stderr)
	}
}

func TestRunSkipsOpenapiPackage(t *testing.T) {
	dir := setupModule(t, "github.com/sillen102/simba", map[string]string{
		"simbaOpenapi/h.go": strings.Replace(svcSrc, "package svc", "package simbaOpenapi", 1),
	})

	if code, stderr := runCmd(t, "./simbaOpenapi"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if exists(filepath.Join(dir, "simbaOpenapi", "simba_docs_gen.go")) {
		t.Error("generated into simbaOpenapi")
	}
}

func TestRunErrors(t *testing.T) {
	t.Run("package error", func(t *testing.T) {
		setupModule(t, "example.com/m", map[string]string{"a.go": "package a\n", "b.go": "package b\n"})

		code, stderr := runCmd(t, ".")
		if code != 2 || !strings.HasPrefix(stderr, "simba-docgen: example.com/m: ") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})

	t.Run("go list fails", func(t *testing.T) {
		setupModule(t, "example.com/m", map[string]string{"main.go": handlerSrc})
		t.Setenv("GOFLAGS", "-mod=bogus")

		code, stderr := runCmd(t)
		if code != 2 || !strings.HasPrefix(stderr, "simba-docgen: go list: ") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})

	t.Run("write fails", func(t *testing.T) {
		dir := setupModule(t, "example.com/m", map[string]string{"main.go": handlerSrc})
		readOnly(t, dir)

		if code, stderr := runCmd(t, "."); code != 2 || !strings.Contains(stderr, "simba_docs_gen.go") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})

	t.Run("remove fails", func(t *testing.T) {
		dir := setupModule(t, "example.com/m", map[string]string{
			"main.go":           "package main\n",
			"simba_docs_gen.go": generatedHeader + "\n\npackage main\n",
		})
		readOnly(t, dir)

		if code, stderr := runCmd(t, "."); code != 2 || !strings.Contains(stderr, "simba_docs_gen.go") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})
}

func readOnly(t *testing.T, dir string) {
	t.Helper()

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestRunFlags(t *testing.T) {
	t.Parallel()

	code, stderr := runCmd(t, "-h")
	if code != 0 || !strings.HasPrefix(stderr, "usage: simba-docgen [flags] [packages]\n\n") ||
		!strings.Contains(stderr, "-check") {
		t.Errorf("help: exit %d, stderr %q", code, stderr)
	}

	code, stderr = runCmd(t, "-bogus")
	if code != 2 || !strings.Contains(stderr, "flag provided but not defined: -bogus") {
		t.Errorf("bad flag: exit %d, stderr %q", code, stderr)
	}
}

func TestCollectDocs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.go"), handlerSrc)
	writeFile(t, filepath.Join(dir, "gen.go"), "package main\n\n// @Summary x\nfunc Gen(a, b int) (int, error) { return 0, nil }\n")

	pkg := goPackage{Dir: dir, ImportPath: "example.com/cmd", Name: "main", GoFiles: []string{"main.go"}}
	docs, err := collectDocs(pkg, "gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs["main.Handle"].Description != "creates a thing." {
		t.Errorf("unexpected docs: %+v", docs)
	}

	pkg = goPackage{Dir: dir, ImportPath: "example.com/lib", Name: "lib", GoFiles: []string{"main.go", "gen.go"}}
	docs, err = collectDocs(pkg, "gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := docs["example.com/lib.Handle"]; !ok || len(docs) != 1 {
		t.Errorf("unexpected docs: %+v", docs)
	}

	writeFile(t, filepath.Join(dir, "bad.go"), "package main\nfunc (")
	pkg.GoFiles = []string{"bad.go"}
	if _, err := collectDocs(pkg, "gen.go"); err == nil {
		t.Error("expected parse error")
	}
}

func TestRender(t *testing.T) {
	t.Parallel()

	got, err := render("p", map[string]docparse.Info{
		"p.B": {
			ID:          "b-id",
			Tags:        []string{"One", "Two"},
			Summary:     "Sum",
			Description: "Line \"1\"\nLine 2",
			StatusCode:  201,
			Deprecated:  true,
			Errors:      []docparse.Error{{Code: 400, Message: "bad"}, {Code: 404, Message: "gone"}},
		},
		"p.A": {Summary: "Only summary"},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := `// Code generated by simba-docgen. DO NOT EDIT.

package p

import simbadocs "github.com/sillen102/simba/simbaOpenapi"

func init() {
	simbadocs.RegisterHandlerDocs(map[string]simbadocs.HandlerDocs{
		"p.A": {
			Summary: "Only summary",
		},
		"p.B": {
			ID:          "b-id",
			Tags:        []string{"One", "Two"},
			Summary:     "Sum",
			Description: "Line \"1\"\nLine 2",
			StatusCode:  201,
			Deprecated:  true,
			Errors: []simbadocs.HandlerError{
				{Code: 400, Message: "bad"},
				{Code: 404, Message: "gone"},
			},
		},
	})
}
`
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if _, err := render("not a name", nil); err == nil {
		t.Error("expected format error for invalid package name")
	}
}
