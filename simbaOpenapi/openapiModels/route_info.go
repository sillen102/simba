package openapiModels

import "github.com/sillen102/simba/simbaErrors"

// RouteInfo stores type information about a route.
type RouteInfo struct {
	Method   string
	Path     string
	Accepts  string
	Produces string
	ReqBody  any
	Params   any
	RespBody any
	// NoResponseBody reports that the handler responds without a body (simba.NoBody), so it defaults to 204.
	NoResponseBody bool
	Handler        any
	AuthModel      any
	AuthHandler    any
	Errors         []simbaErrors.ErrorDoc
}
