package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/settings"
)

type Params struct {
	Name string `path:"name" description:"Who to greet"`
}

type ResponseBody struct {
	Message string `json:"message"`
}

func greet(ctx context.Context, req *simba.Request[simba.NoBody, Params]) (*simba.Response[ResponseBody], error) {
	return &simba.Response[ResponseBody]{
		Body:   ResponseBody{Message: fmt.Sprintf("Hello %s", req.Params.Name)},
		Status: http.StatusOK,
	}, nil
}

// Serves Swagger UI instead of Scalar at http://localhost:9999/docs.
// The same can be set with SIMBA_DOCS_UI=SwaggerUI or `docs-ui: SwaggerUI` in YAML.
// Use settings.Redoc (SIMBA_DOCS_UI=Redoc) for Redoc instead.
// To serve only the spec at /openapi.json without any UI, use settings.WithMountDocsUIEndpoint(false).
func main() {
	app := simba.Default(settings.WithDocsUI(settings.SwaggerUI))
	app.Router.GET("/greet/{name}", simba.Handle(greet))
	app.Start()
}
