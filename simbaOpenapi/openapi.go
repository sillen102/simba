package simbaOpenapi

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/iancoleman/strcase"
	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/sillen102/simba/internal/docparse"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaOpenapi/openapiModels"
)

type OpenAPIGenerator struct {
	fileCache *fileCache

	// RejectUnknownFields marks the struct schemas of request bodies, and the structs nested in them,
	// with additionalProperties: false. Set it when unknown request body fields are rejected
	// (settings.Request.AllowUnknownFields is false) so the document matches the runtime.
	RejectUnknownFields bool
}

func NewOpenAPIGenerator() *OpenAPIGenerator {
	return &OpenAPIGenerator{
		fileCache:           newFileCache(),
		RejectUnknownFields: false,
	}
}

// GenerateDocumentation generates OpenAPI documentation for all routes.
func (g *OpenAPIGenerator) GenerateDocumentation(ctx context.Context, title string, version string, routeInfos []openapiModels.RouteInfo) ([]byte, error) {
	reflector, err := GetReflector()
	if err != nil {
		return nil, fmt.Errorf("failed to create OpenAPI reflector: %w", err)
	}

	if g.RejectUnknownFields {
		reflector.DefaultOptions = append(reflector.DefaultOptions, rejectUnknownFields(routeInfos))
	}

	reflector.SpecEns().Info.Title = title
	reflector.SpecEns().Info.Version = version

	for _, routeInfo := range routeInfos {
		err = g.generateRouteDocumentation(ctx, reflector, &routeInfo)
		if err != nil {
			return nil, fmt.Errorf("failed to generate documentation for route: %w", err)
		}
	}

	schema, err := reflector.Spec.MarshalJSON()
	if err != nil {
		return nil, fmt.Errorf("failed to marshal OpenAPI schema: %w", err)
	}

	return schema, nil
}

// generateRouteDocumentation generates OpenAPI documentation for a route.
func (g *OpenAPIGenerator) generateRouteDocumentation(ctx context.Context, reflector *openapi31.Reflector, routeInfo *openapiModels.RouteInfo) error {
	operationContext, err := reflector.NewOperationContext(routeInfo.Method, routeInfo.Path)
	if err != nil {
		return err
	}

	info := g.getHandlerInfo(ctx, routeInfo.Handler)

	operationContext.SetIsDeprecated(info.Deprecated)
	operationContext.SetID(info.ID)
	operationContext.SetTags(info.Tags...)
	operationContext.SetSummary(info.Summary)
	operationContext.SetDescription(info.Description)

	// Add request body if it exists
	if routeInfo.ReqBody != nil {
		operationContext.AddReqStructure(routeInfo.ReqBody, func(cu *openapi.ContentUnit) {
			cu.ContentType = routeInfo.Accepts
		})
	}

	// Add params if they exist
	if routeInfo.Params != nil {
		operationContext.AddReqStructure(routeInfo.Params)
	}

	// Get response status code
	if info.StatusCode == 0 {
		if routeInfo.NoResponseBody {
			info.StatusCode = http.StatusNoContent // Default for no response body
		} else {
			info.StatusCode = http.StatusOK // Default for response body
		}
	}

	// Add response with the status code
	operationContext.AddRespStructure(routeInfo.RespBody, func(cu *openapi.ContentUnit) {
		cu.HTTPStatus = info.StatusCode
		cu.ContentType = routeInfo.Produces
	})

	responses := errorResponses{}
	// The failures Simba itself returns while reading a request, before the handler runs.
	// RFC 9110: 400 when the request cannot be read, 415 when its media type is not accepted,
	// 422 when the body parses but its content is invalid.
	responses.addDefault(http.StatusBadRequest, "Request body is malformed, or a parameter or the Content-Type header is invalid",
		simbaErrors.ErrorDoc{Status: http.StatusBadRequest, Reason: string(simbaErrors.ReasonInvalidRequest), Detail: "invalid request body"},
		simbaErrors.ErrorDoc{Status: http.StatusBadRequest, Reason: string(simbaErrors.ReasonValidation), Detail: "request validation failed"},
		simbaErrors.ErrorDoc{Status: http.StatusBadRequest, Reason: string(simbaErrors.ReasonInvalidContentType), Detail: "invalid content type"},
	)
	responses.addDefault(http.StatusUnsupportedMediaType, "Content-Type header is missing or names a media type the endpoint does not accept",
		simbaErrors.ErrorDoc{Status: http.StatusUnsupportedMediaType, Reason: string(simbaErrors.ReasonInvalidContentType), Detail: "invalid content type"},
	)
	responses.addDefault(http.StatusUnprocessableEntity, "Request body is valid JSON but its content is invalid: a value has the wrong type or format, a field is unknown, or validation failed",
		simbaErrors.ErrorDoc{Status: http.StatusUnprocessableEntity, Reason: string(simbaErrors.ReasonInvalidRequest), Detail: "invalid request body"},
		simbaErrors.ErrorDoc{Status: http.StatusUnprocessableEntity, Reason: string(simbaErrors.ReasonValidation), Detail: "request validation failed"},
	)

	// Add security if authenticated route
	if routeInfo.AuthHandler != nil {
		authHandler, ok := routeInfo.AuthHandler.(interface {
			GetType() openapiModels.AuthType
			GetName() string
			GetFieldName() string
			GetFormat() string
			GetDescription() string
			GetIn() openapi.In
		})

		if ok {
			switch authHandler.GetType() {
			case openapiModels.AuthTypeBasic:
				ah, _ := routeInfo.AuthHandler.(interface {
					GetName() string
					GetDescription() string
				})
				reflector.SpecEns().SetHTTPBasicSecurity(ah.GetName(), ah.GetDescription())
			case openapiModels.AuthTypeAPIKey:
				reflector.SpecEns().SetAPIKeySecurity(
					authHandler.GetName(),
					authHandler.GetFieldName(),
					authHandler.GetIn(),
					authHandler.GetDescription(),
				)
			case openapiModels.AuthTypeBearer:
				reflector.SpecEns().SetHTTPBearerTokenSecurity(
					authHandler.GetName(),
					authHandler.GetFormat(),
					authHandler.GetDescription(),
				)
			case openapiModels.AuthTypeSessionCookie:
				reflector.SpecEns().ComponentsEns().WithSecuritySchemesItem(
					authHandler.GetName(),
					openapi31.SecuritySchemeOrReference{
						SecurityScheme: (&openapi31.SecurityScheme{
							APIKey: &openapi31.SecuritySchemeAPIKey{
								Name: authHandler.GetFieldName(),
								In:   openapi31.SecuritySchemeAPIKeyIn(authHandler.GetIn()),
							},
						}).WithDescription(authHandler.GetDescription()),
					},
				)
			}

			operationContext.AddSecurity(authHandler.GetName())

			responses.addDefault(http.StatusUnauthorized, "Authorization failed")
			responses.addDefault(http.StatusForbidden, "Access denied")
		}
	}

	for _, e := range info.Errors {
		responses.addDeclared(e.Code, e.Message, "")
	}
	declared := append(errorDocsFromSignature(routeInfo.Handler), routeInfo.Errors...)
	slices.SortStableFunc(declared, func(a, b simbaErrors.ErrorDoc) int { return strings.Compare(a.Reason, b.Reason) })
	for _, e := range declared {
		responses.addDeclared(e.Status, e.Detail, e.Reason)
	}
	responses.addTo(operationContext)

	err = reflector.AddOperation(operationContext)
	if err != nil {
		return err
	}

	return nil
}

// getHandlerInfo extracts the handler information from the handler function.
// Documentation registered at build time (see RegisterHandlerDocs) takes
// precedence; otherwise the handler's source is parsed if it is available.
func (g *OpenAPIGenerator) getHandlerInfo(ctx context.Context, handler any) docparse.Info {
	functionPointer := g.getFunctionPointer(handler)

	// For struct-based handlers (like WebSocket), return minimal info
	if functionPointer == 0 {
		return docparse.Info{
			ID:      "handler",
			Tags:    []string{"Handlers"},
			Summary: "Handler",
		}
	}

	runTimeFunc := g.getFuncRuntime(functionPointer)
	functionFullName := g.getFunctionFullName(runTimeFunc)
	methodName := g.extractMethodNameWithoutReceiver(functionFullName)

	info, ok := lookupHandlerDocs(functionFullName)
	if !ok {
		info = g.getHandlerInfoFromSource(ctx, functionFullName, methodName)
	}

	if info.ID == "" {
		info.ID = strcase.ToKebab(methodName)
	}

	if len(info.Tags) == 0 {
		info.Tags = []string{strcase.ToCamel(g.getPackageName(functionFullName))}
	}

	if info.Summary == "" {
		info.Summary = g.camelToSpaced(strcase.ToCamel(methodName))
	}

	return info
}

// getHandlerInfoFromSource parses the handler's source file to extract its documentation.
func (g *OpenAPIGenerator) getHandlerInfoFromSource(ctx context.Context, functionFullName string, methodName string) docparse.Info {
	functionPackagePath := g.extractPackagePath(functionFullName)
	functionFile := g.getFunctionASTFile(ctx, functionPackagePath, functionFullName)
	return docparse.FromFuncDecl(docparse.FindFuncDecl(functionFile, docparse.ReceiverFromRuntimeName(functionFullName), methodName))
}

// getFunctionPointer gets the function pointer for a handler.
func (g *OpenAPIGenerator) getFunctionPointer(handler any) uintptr {
	val := reflect.ValueOf(handler)

	// For struct-based handlers (like WebSocket handlers), we can't get a function pointer
	// Return 0 to signal that we should skip detailed introspection
	if val.Kind() == reflect.Struct {
		return 0
	}

	return val.Pointer()
}

// getFuncRuntime gets the runtime function for a handler.
func (g *OpenAPIGenerator) getFuncRuntime(handlerPointer uintptr) *runtime.Func {
	if handlerPointer == 0 {
		return nil
	}
	return runtime.FuncForPC(handlerPointer)
}

// getFunctionFullName gets the full name of a function using its pointer.
func (g *OpenAPIGenerator) getFunctionFullName(fn *runtime.Func) string {
	if fn == nil {
		return ""
	}
	return fn.Name()
}

// getFunctionASTFile finds the Go source file containing a handler function.
func (g *OpenAPIGenerator) getFunctionASTFile(ctx context.Context, packagePath string, functionName string) *ast.File {
	if packagePath == "" {
		return nil
	}

	// Get the simple method name without package and receiver
	simpleName := g.getSimpleMethodName(functionName)

	// Check cache first
	if file := g.fileCache.findFunction(simpleName); file != nil {
		return file
	}

	pkgDir := g.findPackageDir(ctx, packagePath)
	if pkgDir == "" {
		return nil
	}

	files, err := filepath.Glob(filepath.Join(pkgDir, "*.go"))
	if err != nil {
		return nil
	}

	sort.Strings(files)

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		node, err := g.parseFile(file)
		if err != nil {
			continue
		}

		// Add file to cache before searching
		g.fileCache.add(file, node)

		// Check if the function is in this file
		if g.fileCache.hasFunction(simpleName) {
			return node
		}
	}

	return nil
}

// parseFile parses a file and returns its AST.
func (g *OpenAPIGenerator) parseFile(fileName string) (*ast.File, error) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, fileName, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}

	return node, nil
}

// extractPackagePath gets the package path from a full function name.
func (g *OpenAPIGenerator) extractPackagePath(fullName string) string {
	// Pointer receiver methods are named pkg.(*Type).Method: the package path ends before ".(".
	if idx := strings.Index(fullName, ".("); idx != -1 {
		return fullName[:idx]
	}

	// For regular functions, package path is everything before the last dot
	lastDot := strings.LastIndex(fullName, ".")
	if lastDot == -1 {
		return ""
	}
	return fullName[:lastDot]
}

// findPackageDir converts a Go import path to a filesystem path.
func (g *OpenAPIGenerator) findPackageDir(ctx context.Context, importPath string) string {
	// Try to use GOPATH first
	gopath := os.Getenv("GOPATH")
	if gopath != "" {
		pkgDir := filepath.Join(gopath, "src", importPath)
		if _, err := os.Stat(pkgDir); err == nil {
			return pkgDir
		}
	}

	// Try to use Go modules
	cmd := exec.CommandContext(ctx, "go", "list", "-f", "{{.Dir}}", importPath)
	output, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(output))
	}

	return ""
}

// extractMethodNameWithoutReceiver gets just the method name from a full function name.
func (g *OpenAPIGenerator) extractMethodNameWithoutReceiver(fullName string) string {
	// Handle methods with receivers (with potential "-fm" suffix)
	// e.g., "github.com/package.(*Type).Method-fm" -> "Method"
	if idx := strings.LastIndex(fullName, "."); idx != -1 {
		name := fullName[idx+1:]
		// Remove "-fm" suffix
		name = strings.Replace(name, "-fm", "", 1)
		return name
	}
	return fullName
}

// getSimpleMethodName extracts just the method name without any package or receiver info.
func (g *OpenAPIGenerator) getSimpleMethodName(fullName string) string {
	// Get the part after the last dot, which should be the method name
	if idx := strings.LastIndex(fullName, "."); idx >= 0 && idx < len(fullName)-1 {
		name := fullName[idx+1:]
		// Remove any "-fm" suffix that Go adds to method function values (e.g., "Method-fm") for methods with receivers
		return strings.Replace(name, "-fm", "", 1)
	}
	return fullName
}

// getPackageName extracts the package name for a handler function given its full name.
func (g *OpenAPIGenerator) getPackageName(fullName string) string {
	// The last path element holds package.function; the package name is what precedes the first dot.
	parts := strings.Split(fullName, "/")
	pkg, _, _ := strings.Cut(parts[len(parts)-1], ".")
	return pkg
}

// camelToSpaced converts a camel case string to a spaced string.
func (g *OpenAPIGenerator) camelToSpaced(s string) string {
	words := strcase.ToDelimited(s, ' ')
	words = strings.ToLower(words)
	return strings.ToUpper(words[:1]) + words[1:]
}
