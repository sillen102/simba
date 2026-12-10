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
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

type optionalAddress struct {
	Zip string `json:"zip"`
}

type optionalBody struct {
	Name    simba.Optional[string]          `json:"name" validate:"min=3,max=20"`
	Age     simba.Optional[int]             `json:"age" validate:"min=1"`
	Email   simba.Optional[string]          `json:"email" validate:"notnull,email"`
	Reason  simba.Optional[string]          `json:"reason" validate:"required_if=Age 1"`
	Address simba.Optional[optionalAddress] `json:"address"`
	Home    simba.Optional[optionalAddress] `json:"home" validate:"notnull"`
	Tags    []simba.Optional[string]        `json:"tags"`
	Size    simba.Optional[int]             `json:"size" default:"10"`
	ID      string                          `json:"id" validate:"required"`
}

func TestOptionalSchema(t *testing.T) {
	t.Parallel()

	routeInfo := []openapiModels.RouteInfo{{
		Method:   http.MethodPatch,
		Path:     "/x",
		Accepts:  mimetypes.ApplicationJSON,
		Produces: mimetypes.ApplicationJSON,
		Handler:  simbaTest.NoTagsHandler,
		ReqBody:  optionalBody{},
		RespBody: optionalBody{},
	}}

	schema, err := simbaOpenapi.NewOpenAPIGenerator().GenerateDocumentation(context.Background(), "Test", "1.0.0", routeInfo)
	assert.NoError(t, err)

	var doc struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	assert.NoError(t, json.Unmarshal(schema, &doc))

	assert.Equal(t, `{"properties":{`+
		`"address":{"oneOf":[{"$ref":"#/components/schemas/SimbaOpenapiTestOptionalAddress"},{"type":"null"}]},`+
		`"age":{"minimum":1,"type":["integer","null"]},`+
		`"email":{"type":"string"},`+
		`"home":{"$ref":"#/components/schemas/SimbaOpenapiTestOptionalAddress"},`+
		`"id":{"type":"string"},`+
		`"name":{"maxLength":20,"minLength":3,"type":["string","null"]},`+
		`"reason":{"type":["string","null"]},`+
		`"size":{"default":10,"type":["integer","null"]},`+
		`"tags":{"items":{"type":["string","null"]},"type":["array","null"]}},`+
		`"required":["id"],"type":"object"}`,
		string(doc.Components.Schemas["SimbaOpenapiTestOptionalBody"]))

	// The wrapper never becomes a component of its own.
	assert.Equal(t, 4, len(doc.Components.Schemas))
	assert.Equal(t, `{"properties":{"zip":{"type":"string"}},"type":"object"}`,
		string(doc.Components.Schemas["SimbaOpenapiTestOptionalAddress"]))
}
