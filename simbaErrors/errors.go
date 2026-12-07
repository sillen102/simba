package simbaErrors

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sillen102/simba/logging"
	"github.com/sillen102/simba/simbaContext"
	"github.com/sillen102/simba/validation"
)

// Reason is a machine-readable, stable error code, written to the `reason` member of the problem body.
// Declare your reasons as typed constants, like the ones below, instead of passing raw strings.
type Reason string

// Reasons used for errors Simba creates itself.
const (
	ReasonInvalidContentType Reason = "InvalidContentType"
	ReasonInvalidRequest     Reason = "InvalidRequest"
	ReasonValidation         Reason = "Validation"
	ReasonUnauthorized       Reason = "Unauthorized"
	ReasonNotFound           Reason = "NotFound"
	ReasonMethodNotAllowed   Reason = "MethodNotAllowed"
)

// DefaultDetail is the detail used when an error provides no public message.
const DefaultDetail = "an unexpected error occurred"

// ProblemContentType is the media type of every error response.
const ProblemContentType = "application/problem+json"

// ErrorDoc is one documented failure of a handler.
type ErrorDoc struct {
	Status int
	Reason string
	Detail string
}

// ErrorDocProvider lists the failures a handler can return.
type ErrorDocProvider interface {
	ErrorDocs() []ErrorDoc
}

// Example returns the problem body of the documented failure with a fixed timestamp, so a generated spec is byte-stable.
func (d ErrorDoc) Example() *ErrorResponse {
	return &ErrorResponse{
		Type:      problemType(d.Reason),
		Title:     http.StatusText(d.Status),
		Status:    d.Status,
		Detail:    d.Detail,
		Reason:    d.Reason,
		Timestamp: time.Unix(0, 0).UTC(),
		TraceID:   "",
		Errors:    nil,
	}
}

type StatusCodeProvider interface {
	StatusCode() int
}

type ErrorCodeProvider interface {
	ErrorCode() string
}

type PublicMessageProvider interface {
	PublicMessage() string
}

type DetailProvider interface {
	Details() any
}

type SimbaError struct {
	statusCode    int
	publicMessage string
	err           error
	details       any    //exhaustruct:optional
	reason        Reason //exhaustruct:optional
}

func NewSimbaError(statusCode int, publicMessage string, err error) *SimbaError {
	return &SimbaError{
		statusCode:    statusCode,
		publicMessage: publicMessage,
		err:           err,
	}
}

func (e *SimbaError) WithDetails(details any) *SimbaError {
	return &SimbaError{
		statusCode:    e.statusCode,
		publicMessage: e.publicMessage,
		err:           e.err,
		details:       details,
		reason:        e.reason,
	}
}

// WithReason returns a copy of the error carrying a machine-readable reason, written to the
// `reason` member of the problem body. An [ErrorCodeProvider] found in the error chain takes precedence.
func (e *SimbaError) WithReason(reason Reason) *SimbaError {
	return &SimbaError{
		statusCode:    e.statusCode,
		publicMessage: e.publicMessage,
		err:           e.err,
		details:       e.details,
		reason:        reason,
	}
}

func (e *SimbaError) Unwrap() error {
	return e.err
}

func (e *SimbaError) Error() string {
	if e.err == nil {
		return e.publicMessage
	}
	return e.err.Error()
}

func (e *SimbaError) StatusCode() int {
	return e.statusCode
}

func (e *SimbaError) PublicMessage() string {
	return e.publicMessage
}

func (e *SimbaError) Details() any {
	return e.details
}

// FieldError describes a problem with a single input.
type FieldError struct {
	// Name of the input as the client sent it: a body member path (roles, address.zip, roles[1]) or a query/path/header parameter name
	Field string `description:"Name of the input as the client sent it: a body member path (roles, address.zip, roles[1]) or a query/path/header parameter name" json:"field" example:"roles" required:"true"`
	// Human-readable, client-safe description of the problem
	Detail string `description:"Human-readable, client-safe description of the problem" json:"detail" example:"agent cannot be combined with buyer or seller" required:"true"`
}

// ErrorResponse is an RFC 9457 problem details object, served as application/problem+json.
type ErrorResponse struct {
	// Problem type: about:blank by default, or the configured base (see SetProblemTypeBase) followed by the reason
	Type string `description:"Problem type: about:blank by default, or the configured base (see SetProblemTypeBase) followed by the reason" json:"type" example:"about:blank" required:"true"`
	// HTTP status text, never per occurrence
	Title string `description:"HTTP status text, never per occurrence" json:"title" example:"Bad Request" required:"true"`
	// HTTP status code
	Status int `description:"HTTP status code" json:"status" example:"400" required:"true"`
	// Human-readable explanation, safe to show to a client
	Detail string `description:"Human-readable explanation, safe to show to a client" json:"detail" example:"request validation failed" required:"true"`
	// Machine-readable, stable error code
	Reason string `description:"Machine-readable, stable error code" json:"reason" example:"Validation" required:"true"`
	// Timestamp of the error (UTC, RFC 3339)
	Timestamp time.Time `description:"Timestamp of the error (UTC, RFC 3339)" json:"timestamp" example:"2026-11-28T10:15:00Z" required:"true"`
	// Trace/request id, when present
	TraceID string `description:"Trace/request id, when present" json:"traceId,omitempty" example:"4bf92f35" required:"false"`
	// Field errors, only for validation failures
	Errors []FieldError `description:"Field errors, only for validation failures" json:"errors,omitempty" required:"false"`
}

// WithErrors sets the field errors on the response and returns it.
func (e *ErrorResponse) WithErrors(errs []FieldError) *ErrorResponse {
	e.Errors = errs
	return e
}

// problemTypeBase holds the base set by SetProblemTypeBase. Nil means about:blank.
var problemTypeBase atomic.Pointer[string]

// SetProblemTypeBase sets the base of the problem type URI written to the `type` member. The reason is
// path-escaped and appended to the base exactly as given, so the base must end in the separator the URI needs
// (for example "/" or ":"). Only path-style and URN bases are supported: query-style bases are not, since the
// reason is escaped for a path segment only. Pass "" (the default) to write about:blank. It is process-wide and safe for
// concurrent use, but it is meant to be called once at startup, before requests are served.
func SetProblemTypeBase(base string) {
	if base == "" {
		problemTypeBase.Store(nil)
		return
	}
	problemTypeBase.Store(&base)
}

// problemType returns the `type` member for a reason.
func problemType(reason string) string {
	base := problemTypeBase.Load()
	if base == nil || reason == "" {
		return "about:blank"
	}
	return *base + url.PathEscape(reason)
}

// NewErrorResponse creates a problem details body for the request. It fills type, title, timestamp and traceId.
// Use it with [WriteErrorResponse] outside of a Simba handler.
func NewErrorResponse(r *http.Request, status int, reason Reason, detail string) *ErrorResponse {
	return &ErrorResponse{
		Type:      problemType(string(reason)),
		Title:     http.StatusText(status),
		Status:    status,
		Detail:    detail,
		Reason:    string(reason),
		Timestamp: time.Now().UTC(),
		TraceID:   simbaContext.GetTraceID(r.Context()),
		Errors:    nil,
	}
}

// WriteErrorResponse writes the problem details body as application/problem+json.
func WriteErrorResponse(w http.ResponseWriter, resp *ErrorResponse) error {
	w.Header().Set("Content-Type", ProblemContentType)
	w.WriteHeader(resp.Status)
	return json.NewEncoder(w).Encode(resp)
}

// WriteError writes err as a problem details response. It logs the full error at error level, but the body only
// contains client-safe members.
//
// status: [SimbaError], else [StatusCodeProvider] anywhere in the chain, else 500.
// reason: [ErrorCodeProvider] anywhere in the chain, else the reason set with [SimbaError.WithReason], else the status text without spaces.
// detail: [PublicMessageProvider] anywhere in the chain, else the [SimbaError] public message, else a fixed text. Never err.Error().
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	statusCode := http.StatusInternalServerError
	var details any

	if simbaErr, ok := errors.AsType[*SimbaError](err); ok && simbaErr != nil {
		statusCode = simbaErr.StatusCode()
		details = simbaErr.Details()
	} else {
		var statusCoder StatusCodeProvider
		if errors.As(err, &statusCoder) {
			statusCode = statusCoder.StatusCode()
		}
	}
	if details == nil {
		var detailProvider DetailProvider
		if errors.As(err, &detailProvider) {
			details = detailProvider.Details()
		}
	}

	var reason Reason
	var codeProvider ErrorCodeProvider
	if errors.As(err, &codeProvider) {
		reason = Reason(codeProvider.ErrorCode())
	}
	if reason == "" {
		reason = reasonFromChain(err)
	}
	if reason == "" {
		reason = Reason(strings.ReplaceAll(http.StatusText(statusCode), " ", ""))
	}

	detail := ""
	var msgProvider PublicMessageProvider
	if errors.As(err, &msgProvider) {
		detail = msgProvider.PublicMessage()
	}
	if detail == "" {
		detail = DefaultDetail
	}

	logger := logging.From(r.Context())
	logger.Error(err.Error(),
		"statusCode", statusCode,
		"error", err,
	)

	resp := NewErrorResponse(r, statusCode, reason, detail)
	fieldErrors, supported := toFieldErrors(details)
	if len(fieldErrors) > 0 {
		resp.WithErrors(fieldErrors)
	}
	if details != nil && !supported {
		logger.Debug("error details dropped from response body", "detailsType", fmt.Sprintf("%T", details))
	}

	if writeErr := WriteErrorResponse(w, resp); writeErr != nil {
		HandleUnexpectedError(w)
	}
}

// reasonFromChain returns the first non-empty reason set via WithReason along the error chain.
func reasonFromChain(err error) Reason {
	for err != nil {
		if simbaErr, ok := err.(*SimbaError); ok && //nolint:errorlint // intentional manual chain walk
			simbaErr != nil && simbaErr.reason != "" {
			return simbaErr.reason
		}
		switch u := err.(type) { //nolint:errorlint // intentional manual chain walk
		case interface{ Unwrap() error }:
			err = u.Unwrap()
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				if reason := reasonFromChain(e); reason != "" {
					return reason
				}
			}
			return ""
		default:
			return ""
		}
	}
	return ""
}

// toFieldErrors converts supported details values to field errors.
// The boolean reports whether the value type is supported.
func toFieldErrors(details any) ([]FieldError, bool) {
	switch d := details.(type) {
	case []FieldError:
		return d, true
	case []validation.ValidationError:
		return fromValidation(d), true
	case validation.ValidationErrors:
		return fromValidation(d), true
	default:
		return nil, false
	}
}

func fromValidation(errs []validation.ValidationError) []FieldError {
	out := make([]FieldError, len(errs))
	for i, e := range errs {
		out[i] = FieldError{Field: e.Field, Detail: e.Err}
	}
	return out
}

// HandleUnexpectedError is a helper function for handling unexpected errors.
func HandleUnexpectedError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", ProblemContentType)
	w.WriteHeader(http.StatusInternalServerError)
}

// Predefined errors for common scenarios.
var (
	ErrInvalidContentType = NewSimbaError(http.StatusUnsupportedMediaType, "invalid content type", errors.New("invalid content type")).
				WithReason(ReasonInvalidContentType)
	ErrInvalidRequest = NewSimbaError(http.StatusUnprocessableEntity, "invalid request", errors.New("failed to decode request body")).
				WithReason(ReasonInvalidRequest)
)
