// Package docparse extracts OpenAPI handler documentation from Go source.
//
// It is shared by the runtime OpenAPI generator (which parses source files when
// they are available) and the simba-docgen CLI (which parses them at build time
// and embeds the result in the binary).
package docparse

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	simbaHttp "github.com/sillen102/simba/http"
)

// Tags for parsing comments.
const (
	idTag          = "@ID"
	tagTag         = "@Tag"
	summaryTag     = "@Summary"
	descriptionTag = "@Description"
	statusCodeTag  = "@StatusCode"
	errorTag       = "@Error"
	deprecatedTag  = "@Deprecated"
)

// Error is a documented error response.
type Error struct {
	Code    int
	Message string
}

// Info is the documentation extracted from a handler's source.
// Fields that could not be determined from the source are left empty.
type Info struct {
	ID          string   //exhaustruct:optional
	Tags        []string //exhaustruct:optional
	Summary     string   //exhaustruct:optional
	Description string   //exhaustruct:optional
	StatusCode  int      //exhaustruct:optional
	Deprecated  bool     //exhaustruct:optional
	Errors      []Error  //exhaustruct:optional
}

// IsZero reports whether no documentation was found.
func (i Info) IsZero() bool {
	return i.ID == "" && len(i.Tags) == 0 && i.Summary == "" && i.Description == "" &&
		i.StatusCode == 0 && !i.Deprecated && len(i.Errors) == 0
}

// FromFuncDecl extracts documentation from a function declaration: comment tags,
// a description (the comment without tags if no @Description is given) and the
// status code returned by the function (if no @StatusCode is given).
func FromFuncDecl(fd *ast.FuncDecl) Info {
	if fd == nil {
		return Info{}
	}

	comment := ""
	if fd.Doc != nil {
		comment = strings.TrimSpace(fd.Doc.Text())
	}

	info := ParseCommentTags(comment)

	if info.Description == "" {
		info.Description = StripTags(comment, fd.Name.Name)
	}

	if info.StatusCode == 0 {
		info.StatusCode = FindStatus(fd)
	}

	return info
}

// FindFuncDecl returns the declaration in file of the function with the given
// receiver type name ("" for plain functions) and name.
func FindFuncDecl(file *ast.File, recv string, name string) *ast.FuncDecl {
	if file == nil {
		return nil
	}

	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Name.Name == name && ReceiverName(fd) == recv {
			return fd
		}
	}

	return nil
}

// ReceiverFromRuntimeName returns the receiver type name of a method given the
// name reported by runtime.FuncForPC, or "" for plain functions.
func ReceiverFromRuntimeName(fullName string) string {
	key := KeyFromRuntimeName(fullName)
	if key == "" {
		return ""
	}
	slash := strings.LastIndex(key, "/")
	parts := strings.Split(key[slash+1:], ".")
	if len(parts) == 3 {
		return parts[1]
	}
	return ""
}

// ParseCommentTags parses the comment for a handler function and extracts information from comment tags.
func ParseCommentTags(comment string) Info {
	lines := strings.Split(strings.TrimSpace(comment), "\n")

	var info Info
	var descLines []string
	insideDesc := false

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, idTag):
			info.ID = strings.TrimSpace(strings.TrimPrefix(line, idTag))
		case strings.HasPrefix(line, tagTag):
			info.Tags = append(info.Tags, strings.TrimSpace(strings.TrimPrefix(line, tagTag)))
		case strings.HasPrefix(line, summaryTag):
			info.Summary = strings.TrimSpace(strings.TrimPrefix(line, summaryTag))
		case strings.HasPrefix(line, descriptionTag):
			insideDesc = true
			text := strings.TrimSpace(strings.TrimPrefix(line, descriptionTag))
			if text != "" {
				descLines = append(descLines, text)
			}
		case strings.HasPrefix(line, statusCodeTag):
			code, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, statusCodeTag)))
			if err != nil {
				continue
			}
			info.StatusCode = code
		case strings.HasPrefix(line, deprecatedTag):
			info.Deprecated = true
		case strings.HasPrefix(line, errorTag):
			insideDesc = false
			errorLine := strings.TrimSpace(strings.TrimPrefix(line, errorTag))
			parts := strings.SplitN(errorLine, " ", 2)
			if len(parts) >= 2 {
				code, err := strconv.Atoi(parts[0])
				if err != nil {
					continue
				}
				info.Errors = append(info.Errors, Error{Code: code, Message: parts[1]})
			}
		case insideDesc:
			descLines = append(descLines, line)
		case strings.HasPrefix(line, "@"):
			insideDesc = false
		}
	}

	info.Description = strings.Join(descLines, "\n")

	return info
}

// StripTags removes tags from a comment so that only the description remains.
func StripTags(comment string, methodName string) string {
	lines := strings.Split(strings.TrimSpace(comment), "\n")
	result := ""

	for _, line := range lines {
		if strings.HasPrefix(line, "@") {
			continue
		}
		result += line + "\n"
	}

	comment = strings.TrimSpace(result)
	if strings.HasPrefix(comment, methodName) {
		comment = strings.TrimSpace(strings.TrimPrefix(comment, methodName))
	}

	return comment
}

// FindStatus looks for a `Status:` field in composite literals returned by the function.
func FindStatus(fd *ast.FuncDecl) int {
	if fd == nil || fd.Body == nil {
		return 0
	}

	var status int

	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if status != 0 {
			return false
		}

		ret, ok := n.(*ast.ReturnStmt)
		if !ok || len(ret.Results) == 0 {
			return true
		}

		for _, result := range ret.Results {
			unary, ok := result.(*ast.UnaryExpr)
			if !ok {
				continue
			}
			cl, ok := unary.X.(*ast.CompositeLit)
			if !ok {
				continue
			}
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if ident, ok := kv.Key.(*ast.Ident); !ok || ident.Name != "Status" {
					continue
				}

				if basicLit, ok := kv.Value.(*ast.BasicLit); ok && basicLit.Kind == token.INT {
					if s, err := strconv.Atoi(basicLit.Value); err == nil {
						status = s
						return false
					}
				}

				// Handle HTTP constant (e.g., http.StatusOK)
				if selExpr, ok := kv.Value.(*ast.SelectorExpr); ok {
					if pkgIdent, ok := selExpr.X.(*ast.Ident); ok && pkgIdent.Name == "http" {
						if code, ok := simbaHttp.HTTPStatusMapping[selExpr.Sel.Name]; ok {
							status = code
							return false
						}
					}
				}
			}
		}
		return true
	})

	return status
}

// Key builds the registry key for a function declared in the package with the
// given import path. recv is the receiver type name (without pointer or type
// parameters), or empty for plain functions. For package main the import path
// must be "main", matching the name the Go runtime reports.
func Key(importPath, recv, name string) string {
	// The runtime escapes dots in the last path element (e.g. gopkg.in/yaml%2ev3).
	// Without a slash LastIndex is -1, so prefix is empty and last is the whole path.
	i := strings.LastIndex(importPath, "/")
	prefix, last := importPath[:i+1], importPath[i+1:]
	key := prefix + strings.ReplaceAll(last, ".", "%2e") + "."
	if recv != "" {
		key += recv + "."
	}
	return key + name
}

// KeyFromRuntimeName converts a name reported by runtime.FuncForPC into a
// registry key, e.g. "example.com/pkg.(*Svc[...]).Handle-fm" becomes
// "example.com/pkg.Svc.Handle". It returns "" for names that cannot be mapped
// to a declaration (e.g. closures).
func KeyFromRuntimeName(fullName string) string {
	name := strings.TrimSuffix(fullName, "-fm")
	name = strings.ReplaceAll(name, "[...]", "")

	slash := strings.LastIndex(name, "/")
	dot := strings.Index(name[slash+1:], ".")
	if dot < 0 {
		return ""
	}
	pkg, rest := name[:slash+1+dot], name[slash+1+dot+1:]

	rest = strings.NewReplacer("(*", "", "(", "", ")", "").Replace(rest)

	// Closures (pkg.fn.func1, pkg.fn.gowrap1, ...) have no declaration of their own.
	parts := strings.Split(rest, ".")
	if len(parts) > 2 {
		return ""
	}
	if len(parts) == 2 && (strings.HasPrefix(parts[1], "func") || strings.HasPrefix(parts[1], "gowrap")) {
		if _, err := strconv.Atoi(strings.TrimLeft(parts[1], "funcgowrap")); err == nil {
			return ""
		}
	}

	return pkg + "." + rest
}

// ReceiverName returns the receiver type name of a method declaration,
// without pointer or type parameters, or "" for plain functions.
func ReceiverName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}

	expr := fd.Recv.List[0].Type
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		case *ast.ParenExpr:
			expr = e.X
		case *ast.Ident:
			return e.Name
		default:
			return ""
		}
	}
}

// LooksLikeHandler reports whether a function signature could be a simba handler:
// at least two parameters and two results, the last of which is error.
func LooksLikeHandler(fd *ast.FuncDecl) bool {
	if fd.Type.Params == nil || fd.Type.Results == nil {
		return false
	}
	if fd.Type.Params.NumFields() < 2 || fd.Type.Results.NumFields() != 2 {
		return false
	}
	results := fd.Type.Results.List
	ident, ok := results[len(results)-1].Type.(*ast.Ident)
	return ok && ident.Name == "error"
}
