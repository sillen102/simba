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
	if err != nil || mediaType != "application/json" {
		return simbaErrors.ErrInvalidContentType.
			WithDetails("expected application/json, got: " + contentType)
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
			nil,
		).WithDetails(errs)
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
		).WithDetails(validationErrors)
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
			).WithDetails("invalid time format: " + timeParseError.Value)
		}

		if syntacticError, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
			return simbaErrors.NewSimbaError(
				http.StatusUnprocessableEntity,
				"invalid request body",
				syntacticError,
			).WithDetails("invalid syntax at offset: " + strconv.FormatInt(syntacticError.ByteOffset, 10))
		}

		if semanticError, ok := errors.AsType[*json.SemanticError](err); ok && isTypeMismatch(semanticError) {
			return simbaErrors.NewSimbaError(
				http.StatusUnprocessableEntity,
				"invalid request body",
				semanticError,
			).WithDetails("invalid type for field: " + string(semanticError.JSONPointer) + ", expected " + semanticError.GoType.String())
		}

		// Default case for JSON decoding errors
		return simbaErrors.NewSimbaError(
			http.StatusUnprocessableEntity,
			"invalid request body",
			err,
		).WithDetails("error decoding JSON")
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
