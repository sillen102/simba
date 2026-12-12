package simbaOpenapi

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/sillen102/simba/simbaErrors"
)

type statusResponse struct {
	defaultDescription string
	defaultExamples    map[string]*simbaErrors.ErrorResponse
	details            []string
	examples           map[string]*simbaErrors.ErrorResponse
}

// errorResponses collects the error responses of one operation, one per status.
type errorResponses map[int]*statusResponse

func (e errorResponses) forStatus(status int) *statusResponse {
	r, ok := e[status]
	if !ok {
		r = &statusResponse{defaultDescription: "", defaultExamples: nil, details: nil, examples: map[string]*simbaErrors.ErrorResponse{}}
		e[status] = r
	}
	return r
}

// addDefault documents a status that is replaced as soon as something declares it, with an example per doc.
func (e errorResponses) addDefault(status int, description string, docs ...simbaErrors.ErrorDoc) {
	r := e.forStatus(status)
	r.defaultDescription = description
	r.defaultExamples = make(map[string]*simbaErrors.ErrorResponse, len(docs))
	for _, d := range docs {
		r.defaultExamples[d.Reason] = d.Example()
	}
}

// addDeclared documents a declared failure. An empty reason adds only the description.
func (e errorResponses) addDeclared(status int, detail, reason string) {
	r := e.forStatus(status)
	if _, seen := r.examples[reason]; seen {
		return
	}
	if !slices.Contains(r.details, detail) {
		r.details = append(r.details, detail)
	}
	if reason != "" {
		r.examples[reason] = simbaErrors.ErrorDoc{Status: status, Reason: reason, Detail: detail}.Example()
	}
}

// addTo adds the responses with statuses ascending and examples sorted by reason, so the spec is byte-stable.
func (e errorResponses) addTo(operationContext openapi.OperationContext) {
	for _, status := range slices.Sorted(maps.Keys(e)) {
		r, ok := e[status]
		if !ok {
			continue
		}
		description, examples := r.defaultDescription, r.defaultExamples
		if len(r.details) > 0 {
			description, examples = strings.Join(r.details, "; "), r.examples
		}
		operationContext.AddRespStructure((*simbaErrors.ErrorResponse)(nil), func(cu *openapi.ContentUnit) {
			cu.ContentType = simbaErrors.ProblemContentType
			cu.HTTPStatus = status
			cu.Description = description
			cu.Customize = func(cor openapi.ContentOrReference) {
				ror, ok := cor.(*openapi31.ResponseOrReference)
				if !ok || ror.Response == nil || len(examples) == 0 {
					return
				}
				media, ok := ror.Response.Content[simbaErrors.ProblemContentType]
				if !ok {
					return
				}
				media.Examples = make(map[string]openapi31.ExampleOrReference, len(examples))
				for reason, example := range examples {
					var value any = example
					media.Examples[reason] = openapi31.ExampleOrReference{Example: &openapi31.Example{Value: &value}}
				}
				ror.Response.Content[simbaErrors.ProblemContentType] = media
			}
		})
	}
}

// errorDocsFromSignature returns the docs of the handler's error return type, when that type is concrete and
// implements [simbaErrors.ErrorDocProvider]. An interface type such as error documents nothing.
func errorDocsFromSignature(handler any) []simbaErrors.ErrorDoc {
	t := reflect.TypeOf(handler)
	if t == nil || t.Kind() != reflect.Func || t.NumOut() == 0 {
		return nil
	}
	errType := t.Out(t.NumOut() - 1)
	var v reflect.Value
	switch errType.Kind() {
	case reflect.Interface:
		return nil
	case reflect.Pointer:
		// a pointer to a zero value, so value and pointer receivers both work
		v = reflect.New(errType.Elem())
	default:
		v = reflect.Zero(errType)
	}
	if p, ok := v.Interface().(simbaErrors.ErrorDocProvider); ok {
		return p.ErrorDocs()
	}
	return nil
}
