package simbaOpenapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/mimetypes"
	"github.com/sillen102/simba/simbaOpenapi"
	"github.com/sillen102/simba/simbaOpenapi/openapiModels"
	"github.com/sillen102/simba/simbaTest/assert"
)

func noBodyHandler(_ context.Context, _ *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
	return &simba.Response[simba.NoBody]{}, nil
}

func generate(g *simbaOpenapi.OpenAPIGenerator, reqBody, respBody any) ([]byte, error) {
	return g.GenerateDocumentation(context.Background(), "Test", "1.0.0", []openapiModels.RouteInfo{{
		Method:   http.MethodPost,
		Path:     "/test",
		Accepts:  mimetypes.ApplicationJSON,
		Produces: mimetypes.ApplicationJSON,
		Handler:  noBodyHandler,
		ReqBody:  reqBody,
		RespBody: respBody,
		Params:   simba.NoParams{},
	}})
}

type nested struct {
	Name string `json:"name"`
}

func TestValidateTagWithoutValueFails(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]any{
		"max on string": struct {
			S string `json:"s" validate:"max"`
		}{},
		"min on integer": struct {
			I int `json:"i" validate:"min"`
		}{},
		"min on untyped": struct {
			A any `json:"a" validate:"min"`
		}{},
		"max on untyped": struct {
			A any `json:"a" validate:"max"`
		}{},
		"max not a number": struct {
			S string `json:"s" validate:"max=abc"`
		}{},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := generate(simbaOpenapi.NewOpenAPIGenerator(), body, simba.NoBody{})
			assert.Error(t, err)
		})
	}
}

type customJSON struct {
	Name string `json:"name"`
}

func (c *customJSON) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &c.Name) }

type rejectReq struct {
	Nested  nested            `json:"nested"`
	Ptr     *nested           `json:"ptr"`
	Custom  customJSON        `json:"custom"`
	Map     map[string]string `json:"map"`
	Untyped any               `json:"untyped"`
}

type rejectResp struct {
	ID string `json:"id"`
}

func schemas(t *testing.T, raw []byte) map[string]map[string]any {
	t.Helper()
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	assert.NoError(t, json.Unmarshal(raw, &doc))
	return doc.Components.Schemas
}

func TestRejectUnknownFields(t *testing.T) {
	t.Parallel()

	g := simbaOpenapi.NewOpenAPIGenerator()
	g.RejectUnknownFields = true
	raw, err := generate(g, rejectReq{}, rejectResp{})
	assert.NoError(t, err)
	s := schemas(t, raw)

	assert.Equal(t, false, s["SimbaOpenapiTestRejectReq"]["additionalProperties"])
	assert.Equal(t, false, s["SimbaOpenapiTestNested"]["additionalProperties"])
	for _, open := range []string{"SimbaOpenapiTestCustomJSON", "SimbaOpenapiTestRejectResp"} {
		_, ok := s[open]["additionalProperties"]
		assert.False(t, ok, "%s must stay open: %v", open, s[open])
	}
	mapProp := s["SimbaOpenapiTestRejectReq"]["properties"].(map[string]any)["map"].(map[string]any)
	assert.Equal(t, "string", mapProp["additionalProperties"].(map[string]any)["type"])
}

func TestRejectUnknownFieldsOffLeavesSchemasOpen(t *testing.T) {
	t.Parallel()

	raw, err := generate(simbaOpenapi.NewOpenAPIGenerator(), rejectReq{}, rejectResp{})
	assert.NoError(t, err)
	_, ok := schemas(t, raw)["SimbaOpenapiTestRejectReq"]["additionalProperties"]
	assert.False(t, ok)
}
