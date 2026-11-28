package simba

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/sillen102/simba/logging"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/settings"
	"github.com/sillen102/simba/simbaContext"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/validation"
)

// closeRequestBody automatically closes the Request body after processing.
func closeRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func(Body io.ReadCloser) {
			err := Body.Close()
			if err != nil {
				logging.From(r.Context()).Error("error closing Request body", "error", err)
			}
		}(r.Body)
		next.ServeHTTP(w, r)
	})
}

// injectRequestSettings injects the application Simba into the Request context.
func injectRequestSettings(next http.Handler, requestSettings *settings.Request) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), simbaContext.RequestSettingsKey, requestSettings)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// getConfigurationFromContext retrieves Request from the given context.
// Returns the request Simba stored in the context or zero value for Request if not found in the context.
func getConfigurationFromContext(ctx context.Context) *settings.Request {
	requestSettings, ok := ctx.Value(simbaContext.RequestSettingsKey).(*settings.Request)
	if !ok {
		// Return a default or zero value, or handle the absence of Request appropriately
		return new(settings.DefaultRequestSettings())
	}
	return requestSettings
}

// handleJsonBody decodes the request body if it is not of NoBody type and unmarshalls it into the model
// If the content type is not "application/json", returns an error
// If the request body is of NoBody type, returns nil
// If there are validation errors for the request body, returns an error.
func handleJsonBody[RequestBody any](r *http.Request, req *RequestBody) error {
	if _, isNoBody := any(*req).(models.NoBody); isNoBody {
		return nil
	}

	contentType := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	switch {
	case contentType != "" && err != nil:
		// The header itself is malformed: a client error in the request, not an unsupported media type.
		return malformedContentType("invalid media type", err)
	case err != nil || mediaType != "application/json":
		return simbaErrors.ErrInvalidContentType.
			WithDetails([]simbaErrors.FieldError{{Field: "Content-Type", Detail: "expected application/json"}})
	}

	requestSettings := getConfigurationFromContext(r.Context())
	if requestSettings.LogRequestBody {
		logging.From(r.Context()).Info("request body", "body", r.Body)
	}

	err = readJson(r.Body, requestSettings, req)
	if err != nil {
		return err
	}

	// Handle setting defaults on request body fields
	errs := setDefaultsFromTags(req)
	if len(errs) > 0 {
		return simbaErrors.NewSimbaError(
			http.StatusInternalServerError,
			"invalid default value(s)",
			joinValidationErrors(errs),
		)
	}

	var validationTarget any = req
	v := reflect.ValueOf(req)
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		elem := v.Elem()
		if elem.Kind() == reflect.Pointer && !elem.IsNil() {
			validationTarget = elem.Interface()
		}
	}

	if validationErrors := validation.ValidateStruct(validationTarget); len(validationErrors) > 0 {
		return simbaErrors.NewSimbaError(
			http.StatusBadRequest,
			"request validation failed",
			nil,
		).WithReason(simbaErrors.ReasonValidation).WithDetails(validationErrors)
	}

	return nil
}

// readJson reads the JSON body and unmarshalls it into the model using encoding/json/v2.
func readJson(body io.ReadCloser, requestSettings *settings.Request, model any) error {
	err := json.UnmarshalRead(body, model, json.RejectUnknownMembers(!requestSettings.AllowUnknownFields))
	if err != nil {
		if timeParseError, ok := errors.AsType[*time.ParseError](err); ok {
			return simbaErrors.NewSimbaError(
				http.StatusUnprocessableEntity,
				"invalid request body",
				timeParseError,
			).WithReason(simbaErrors.ReasonInvalidRequest)
		}

		if syntacticError, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
			return simbaErrors.NewSimbaError(
				http.StatusBadRequest,
				"invalid request body",
				syntacticError,
			).WithReason(simbaErrors.ReasonInvalidRequest)
		}

		if semanticError, ok := errors.AsType[*json.SemanticError](err); ok && isTypeMismatch(semanticError) {
			return simbaErrors.NewSimbaError(
				http.StatusUnprocessableEntity,
				"invalid request body",
				semanticError,
			).WithReason(simbaErrors.ReasonInvalidRequest).
				WithDetails([]simbaErrors.FieldError{{
					Field:  jsonPointerToField(string(semanticError.JSONPointer)),
					Detail: "expected " + jsonTypeName(semanticError.GoType),
				}})
		}

		// Default case for JSON decoding errors
		return simbaErrors.NewSimbaError(
			http.StatusUnprocessableEntity,
			"invalid request body",
			err,
		).WithReason(simbaErrors.ReasonInvalidRequest)
	}
	return nil
}

// isTypeMismatch reports whether the semantic error is a JSON value that does not fit its Go type,
// as opposed to e.g. an unknown object member.
func isTypeMismatch(err *json.SemanticError) bool {
	if err.GoType == nil || err.JSONKind == 0 {
		return false
	}
	return err.Err == nil || !strings.Contains(err.Err.Error(), "unknown object member name")
}

// setDefaultsFromTags sets default vavalidation.lues for all zero-valued fields in a struct.
func setDefaultsFromTags(model any) []validation.ValidationError {
	var errs []validation.ValidationError
	v := reflect.ValueOf(model)

	// Dereference all pointer levels until we reach the struct
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return errs
		}
		v = v.Elem()
	}

	// Ensure we have a struct
	if v.Kind() != reflect.Struct {
		return errs
	}

	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		fieldValue := v.Field(i)
		structField := t.Field(i)
		if fieldValue.CanSet() && fieldValue.IsZero() {
			if err := setDefaultValue(fieldValue, structField); err != nil {
				errs = append(errs, *err)
			}
		}
	}
	return errs
}

// joinValidationErrors joins validation errors into a single internal error that is never written to the response body.
func joinValidationErrors(errs []validation.ValidationError) error {
	joined := make([]error, len(errs))
	for i, e := range errs {
		joined[i] = e
	}
	return errors.Join(joined...)
}

// jsonPointerToField converts a JSON pointer such as /address/zip or /roles/1 to the
// field notation used in error bodies: address.zip or roles[1].
func jsonPointerToField(pointer string) string {
	var b strings.Builder
	for _, seg := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		if seg == "" {
			continue
		}
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		if _, err := strconv.Atoi(seg); err == nil {
			b.WriteByte('[')
			b.WriteString(seg)
			b.WriteByte(']')
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(seg)
	}
	if b.Len() == 0 {
		return "body"
	}
	return b.String()
}

// jsonTypeName describes a Go type as the JSON type a client is expected to send,
// without exposing Go type names.
func jsonTypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "number"
	case reflect.String:
		return "string"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct, reflect.Map:
		return "object"
	default:
		return "a different type"
	}
}

// malformedContentType is a 400 for a Content-Type header that cannot be parsed. A well-formed header naming
// the wrong media type is a 415 instead (see [simbaErrors.ErrInvalidContentType]).
func malformedContentType(detail string, err error) *simbaErrors.SimbaError {
	return simbaErrors.NewSimbaError(http.StatusBadRequest, "invalid content type", err).
		WithReason(simbaErrors.ReasonInvalidContentType).
		WithDetails([]simbaErrors.FieldError{{Field: "Content-Type", Detail: detail}})
}
