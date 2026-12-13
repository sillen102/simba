package simbaOpenapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/mimetypes"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaOpenapi"
	"github.com/sillen102/simba/simbaOpenapi/openapiModels"
	"github.com/sillen102/simba/simbaTest"
	"github.com/stretchr/testify/assert"
)

const errorDocsPath = "/test/{id}"

func errorDocsRoute(handler any, errs []simbaErrors.ErrorDoc) openapiModels.RouteInfo {
	return openapiModels.RouteInfo{
		Method:   http.MethodPost,
		Path:     errorDocsPath,
		Accepts:  mimetypes.ApplicationJSON,
		Produces: mimetypes.ApplicationJSON,
		Handler:  handler,
		ReqBody:  simbaTest.RequestBody{},
		RespBody: simbaTest.ResponseBody{},
		Params:   simbaTest.Params{},
		Errors:   errs,
	}
}

func generateRaw(t *testing.T, route openapiModels.RouteInfo) []byte {
	t.Helper()
	schema, err := simbaOpenapi.NewOpenAPIGenerator().GenerateDocumentation(context.Background(), "Test", "1.0.0", []openapiModels.RouteInfo{route})
	assert.NoError(t, err)
	return schema
}

// responsesOf returns the responses of the route's POST operation.
func responsesOf(t *testing.T, schema []byte) map[string]map[string]any {
	t.Helper()
	var doc map[string]any
	assert.NoError(t, json.Unmarshal(schema, &doc))
	raw := doc["paths"].(map[string]any)[errorDocsPath].(map[string]any)["post"].(map[string]any)["responses"].(map[string]any)
	out := make(map[string]map[string]any, len(raw))
	for k, v := range raw {
		out[k] = v.(map[string]any)
	}
	return out
}

func problemMedia(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	content := resp["content"].(map[string]any)
	assert.Equal(t, 1, len(content), "content types: %v", content)
	media, ok := content["application/problem+json"].(map[string]any)
	assert.True(t, ok, "not application/problem+json: %v", content)
	assert.Equal(t, "#/components/schemas/SimbaErrorsErrorResponse", media["schema"].(map[string]any)["$ref"])
	return media
}

func exampleKeys(media map[string]any) []string {
	examples, _ := media["examples"].(map[string]any)
	keys := make([]string, 0, len(examples))
	for k := range examples {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestErrorDocs_ReasonsPerStatus(t *testing.T) {
	t.Parallel()

	schema := generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, []simbaErrors.ErrorDoc{
		{Status: 404, Reason: "UserNotFound", Detail: "user missing"},
		{Status: 404, Reason: "AgencyNotFound", Detail: "agency missing"},
		{Status: 409, Reason: "Taken", Detail: "name taken"},
	}))
	responses := responsesOf(t, schema)

	notFound := responses["404"]
	assert.Equal(t, "agency missing; user missing", notFound["description"])
	media := problemMedia(t, notFound)
	assert.Equal(t, []string{"AgencyNotFound", "UserNotFound"}, exampleKeys(media))

	example := media["examples"].(map[string]any)["UserNotFound"].(map[string]any)["value"].(map[string]any)
	assert.Equal(t, map[string]any{
		"type":      "about:blank",
		"title":     "Not Found",
		"status":    float64(404),
		"detail":    "user missing",
		"reason":    "UserNotFound",
		"timestamp": "1970-01-01T00:00:00Z",
	}, any(example))

	conflict := responses["409"]
	assert.Equal(t, "name taken", conflict["description"])
	assert.Equal(t, []string{"Taken"}, exampleKeys(problemMedia(t, conflict)))
}

func TestErrorDocs_DefaultsReplacedOnlyWhereDeclared(t *testing.T) {
	t.Parallel()

	schema := generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, []simbaErrors.ErrorDoc{
		{Status: 422, Reason: "BadAddress", Detail: "address is not valid"},
	}))
	responses := responsesOf(t, schema)

	assert.Equal(t, "address is not valid", responses["422"]["description"])
	assert.Equal(t, []string{"BadAddress"}, exampleKeys(problemMedia(t, responses["422"])))
	assert.Equal(t, "Request body is malformed, or a parameter or the Content-Type header is invalid", responses["400"]["description"])
	assert.Equal(t, []string{"InvalidContentType", "InvalidRequest", "Validation"}, exampleKeys(problemMedia(t, responses["400"])))
	assert.Equal(t, "Content-Type header is missing or names a media type the endpoint does not accept", responses["415"]["description"])
	assert.Equal(t, []string{"InvalidContentType"}, exampleKeys(problemMedia(t, responses["415"])))
	_, has500 := responses["500"]
	assert.False(t, has500, "Simba never returns 500 itself")
}

func TestErrorDocs_ReplacesAuthDefaults(t *testing.T) {
	t.Parallel()

	route := errorDocsRoute(simbaTest.BearerTokenAuthHandler, []simbaErrors.ErrorDoc{
		{Status: 401, Reason: "TokenExpired", Detail: "token expired"},
	})
	route.AuthHandler = simbaTest.BearerAuthAuthenticationHandler
	route.AuthModel = simbaTest.User{}
	responses := responsesOf(t, generateRaw(t, route))

	assert.Equal(t, "token expired", responses["401"]["description"])
	assert.Equal(t, []string{"TokenExpired"}, exampleKeys(problemMedia(t, responses["401"])))
	assert.Equal(t, "Access denied", responses["403"]["description"])
}

func TestErrorDocs_MergesWithErrorComment(t *testing.T) {
	t.Parallel()

	// simbaTest.TagsHandler declares "@Error 409 Resource already exists."
	schema := generateRaw(t, errorDocsRoute(simbaTest.TagsHandler, []simbaErrors.ErrorDoc{
		{Status: 409, Reason: "NameTaken", Detail: "name taken"},
	}))
	conflict := responsesOf(t, schema)["409"]

	assert.Equal(t, "Resource already exists.; name taken", conflict["description"])
	assert.Equal(t, []string{"NameTaken"}, exampleKeys(problemMedia(t, conflict)))
}

func TestErrorDocs_DuplicatesAppearOnce(t *testing.T) {
	t.Parallel()

	doc := simbaErrors.ErrorDoc{Status: 404, Reason: "UserNotFound", Detail: "user missing"}
	notFound := responsesOf(t, generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, []simbaErrors.ErrorDoc{doc, doc})))["404"]

	assert.Equal(t, "user missing", notFound["description"])
	assert.Equal(t, []string{"UserNotFound"}, exampleKeys(problemMedia(t, notFound)))
}

func TestErrorDocs_OutputIsStable(t *testing.T) {
	t.Parallel()

	docs := []simbaErrors.ErrorDoc{
		{Status: 409, Reason: "Taken", Detail: "name taken"},
		{Status: 404, Reason: "UserNotFound", Detail: "user missing"},
		{Status: 404, Reason: "AgencyNotFound", Detail: "agency missing"},
	}
	reversed := slices.Clone(docs)
	slices.Reverse(reversed)

	first := generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, docs))
	assert.Equal(t, string(first), string(generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, docs))))
	assert.Equal(t, string(first), string(generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, reversed))))
}

func TestErrorDocs_FirstDeclarationWinsForSameStatusAndReason(t *testing.T) {
	t.Parallel()

	schema := generateRaw(t, errorDocsRoute(simbaTest.NoTagsHandler, []simbaErrors.ErrorDoc{
		{Status: 404, Reason: "UserNotFound", Detail: "first detail"},
		{Status: 404, Reason: "UserNotFound", Detail: "second detail"},
	}))
	notFound := responsesOf(t, schema)["404"]

	assert.Equal(t, "first detail", notFound["description"])
	media := problemMedia(t, notFound)
	assert.Equal(t, []string{"UserNotFound"}, exampleKeys(media))
	value := media["examples"].(map[string]any)["UserNotFound"].(map[string]any)["value"].(map[string]any)
	assert.Equal(t, "first detail", value["detail"])
}

// getUserError is a handler-specific error type: its docs come from the handler signature.
type getUserError struct{ reason string }

func (e *getUserError) Error() string { return e.reason }
func (getUserError) ErrorDocs() []simbaErrors.ErrorDoc {
	return []simbaErrors.ErrorDoc{
		{Status: 404, Reason: "UserNotFound", Detail: "user missing"},
		{Status: 409, Reason: "Taken", Detail: "name taken"},
	}
}

func typedErrorHandler(_ context.Context, _ *simba.Request[simbaTest.RequestBody, simbaTest.Params]) (*simba.Response[simbaTest.ResponseBody], *getUserError) {
	return nil, nil
}

func TestErrorDocs_FromHandlerSignature(t *testing.T) {
	t.Parallel()

	responses := responsesOf(t, generateRaw(t, errorDocsRoute(typedErrorHandler, nil)))

	assert.Equal(t, "user missing", responses["404"]["description"])
	assert.Equal(t, []string{"UserNotFound"}, exampleKeys(problemMedia(t, responses["404"])))
	assert.Equal(t, "name taken", responses["409"]["description"])
}

type valueError string

func (e valueError) Error() string { return string(e) }
func (valueError) ErrorDocs() []simbaErrors.ErrorDoc {
	return []simbaErrors.ErrorDoc{{Status: 410, Reason: "Gone", Detail: "user deleted"}}
}

func valueErrorHandler(_ context.Context, _ *simba.Request[simbaTest.RequestBody, simbaTest.Params]) (*simba.Response[simbaTest.ResponseBody], valueError) {
	return nil, ""
}

func TestErrorDocs_FromValueTypeSignature(t *testing.T) {
	t.Parallel()

	responses := responsesOf(t, generateRaw(t, errorDocsRoute(valueErrorHandler, nil)))
	assert.Equal(t, "user deleted", responses["410"]["description"])
}
