package simbaOpenapi

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sillen102/simba/simbaTest/assert"
)

func TestExtractPackagePath(t *testing.T) {
	g := NewOpenAPIGenerator()
	for name, want := range map[string]string{
		"nodot":                             "",
		"a.b":                               "a",
		"github.com/x/pkg.Func":             "github.com/x/pkg",
		"github.com/x/pkg.(*Type).Method":   "github.com/x/pkg",
		"github.com/x/pkg.Type.Method-fm":   "github.com/x/pkg.Type",
		"github.com/x/pkg.Func.func1(arg)":  "github.com/x/pkg.Func",
		"github.com/x/pkg.(*Type).Method-f": "github.com/x/pkg",
	} {
		assert.Equal(t, want, g.extractPackagePath(name), "input %q", name)
	}
}

func TestExtractMethodNameWithoutReceiver(t *testing.T) {
	g := NewOpenAPIGenerator()
	for name, want := range map[string]string{
		"nodot-fm":                           "nodot-fm",
		"a.Method":                           "Method",
		"github.com/x/pkg.(*Type).Method-fm": "Method",
	} {
		assert.Equal(t, want, g.extractMethodNameWithoutReceiver(name), "input %q", name)
	}
}

func TestGetSimpleMethodName(t *testing.T) {
	g := NewOpenAPIGenerator()
	for name, want := range map[string]string{
		"nodot-fm":                           "nodot-fm",
		".Method":                            "Method",
		"pkg.":                               "pkg.",
		"github.com/x/pkg.(*Type).Method-fm": "Method",
	} {
		assert.Equal(t, want, g.getSimpleMethodName(name), "input %q", name)
	}
}

func TestGetPackageName(t *testing.T) {
	g := NewOpenAPIGenerator()
	for name, want := range map[string]string{
		"nodot":                           "nodot",
		"pkg.Func":                        "pkg",
		"github.com/x/pkg.(*Type).Method": "pkg",
		"github.com/x.y/pkg.Func":         "pkg",
	} {
		assert.Equal(t, want, g.getPackageName(name), "input %q", name)
	}
}

func TestFindPackageDir_UsesGOPATH(t *testing.T) {
	gopath := t.TempDir()
	importPath := "example.invalid/gopathonly"
	want := filepath.Join(gopath, "src", importPath)
	assert.NoError(t, os.MkdirAll(want, 0o755))
	t.Setenv("GOPATH", gopath)

	assert.Equal(t, want, NewOpenAPIGenerator().findPackageDir(context.Background(), importPath))
}

func TestFindPackageDir_FallsBackToGoList(t *testing.T) {
	t.Setenv("GOPATH", "")
	g := NewOpenAPIGenerator()

	dir := g.findPackageDir(context.Background(), "github.com/sillen102/simba/simbaOpenapi")
	wd, err := os.Getwd()
	assert.NoError(t, err)
	assert.Equal(t, wd, dir)

	assert.Equal(t, "", g.findPackageDir(context.Background(), "example.invalid/missing"))
}
