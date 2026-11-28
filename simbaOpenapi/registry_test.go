package simbaOpenapi_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/sillen102/simba/mimetypes"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/simbaOpenapi"
	"github.com/sillen102/simba/simbaOpenapi/openapiModels"
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

// registeredHandler is documented here in source as well, to verify that
// registered documentation takes precedence over parsing the source.
// @Tag FromSource
// @Summary from source
func registeredHandler(_ context.Context, _ *models.Request[simbaTest.RequestBody, simbaTest.Params]) (*models.Response[simbaTest.ResponseBody], error) {
	return &models.Response[simbaTest.ResponseBody]{}, nil
}

type registeredReceiver struct{}

func (*registeredReceiver) Handle(_ context.Context, _ *models.Request[simbaTest.RequestBody, simbaTest.Params]) (*models.Response[simbaTest.ResponseBody], error) {
	return &models.Response[simbaTest.ResponseBody]{}, nil
}

func TestRegisteredHandlerDocs(t *testing.T) {
	t.Parallel()

	simbaOpenapi.RegisterHandlerDocs(map[string]simbaOpenapi.HandlerDocs{
		"github.com/sillen102/simba/simbaOpenapi_test.registeredHandler": {
			ID:          "registered-id",
			Tags:        []string{"Registered"},
			Summary:     "registered summary",
			Description: "registered description",
			StatusCode:  http.StatusCreated,
			Deprecated:  true,
			Errors:      []simbaOpenapi.HandlerError{{Code: http.StatusConflict, Message: "Conflict"}},
		},
		"github.com/sillen102/simba/simbaOpenapi_test.registeredReceiver.Handle": {
			Tags: []string{"ReceiverTag"},
		},
	})

	testCases := []struct {
		name        string
		handler     any
		id          string
		tags        []string
		summary     string
		description string
		status      string
		deprecated  bool
	}{
		{
			name:        "registered docs take precedence over source",
			handler:     registeredHandler,
			id:          "registered-id",
			tags:        []string{"Registered"},
			summary:     "registered summary",
			description: "registered description",
			status:      "201",
			deprecated:  true,
		},
		{
			name:        "missing fields fall back to name-based defaults",
			handler:     (&registeredReceiver{}).Handle,
			id:          "handle",
			tags:        []string{"ReceiverTag"},
			summary:     "Handle",
			description: "",
			status:      "200",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := "/registered/{id}"
			schema, err := simbaOpenapi.NewOpenAPIGenerator().GenerateDocumentation(context.Background(), "Test", "1.0.0", []openapiModels.RouteInfo{{
				Method:   http.MethodPost,
				Path:     path,
				Accepts:  mimetypes.ApplicationJSON,
				Produces: mimetypes.ApplicationJSON,
				Handler:  tc.handler,
				ReqBody:  simbaTest.RequestBody{},
				RespBody: simbaTest.ResponseBody{},
				Params:   simbaTest.Params{},
			}})
			assert.NoError(t, err)

			op := unmarshalJSON(t, schema).Paths.MapOfPathItemValues[path].Post
			assert.Equal(t, tc.id, *op.ID)
			assert.ContainsInAnyOrder(t, tc.tags, op.Tags)
			assert.Equal(t, tc.summary, *op.Summary)
			if tc.description != "" {
				assert.Equal(t, tc.description, *op.Description)
			}
			_, ok := op.Responses.MapOfResponseOrReferenceValues[tc.status]
			assert.True(t, ok)
			if tc.deprecated {
				assert.True(t, *op.Deprecated)
				_, ok = op.Responses.MapOfResponseOrReferenceValues["409"]
				assert.True(t, ok)
			}
		})
	}
}
