package simbaErrors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sillen102/simba/simbaContext"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest/assert"
)

// codedErr implements ErrorCodeProvider.
type codedErr struct{ code string }

func (e codedErr) Error() string     { return "internal coded error: secret-token" }
func (e codedErr) ErrorCode() string { return e.code }

// statusErr implements StatusCodeProvider and PublicMessageProvider.
type statusErr struct {
	status int
	msg    string
}

func (e statusErr) Error() string         { return "internal status error: secret-token" }
func (e statusErr) StatusCode() int       { return e.status }
func (e statusErr) PublicMessage() string { return e.msg }

// detailErr implements DetailProvider.
type detailErr struct{ details any }

func (e detailErr) Error() string { return "internal detail error: secret-token" }
func (e detailErr) Details() any  { return e.details }

// emptyMsgErr implements PublicMessageProvider with an empty message.
type emptyMsgErr struct{}

func (emptyMsgErr) Error() string         { return "internal: secret-token" }
func (emptyMsgErr) PublicMessage() string { return "" }

var allMembers = []string{"type", "title", "status", "detail", "reason", "timestamp", "traceId", "errors"}

func TestWriteError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		err            error
		traceID        string
		wantStatus     int
		wantTitle      string
		wantReason     string
		wantDetail     string
		wantErrors     []simbaErrors.FieldError
		wantNoInternal string
	}{
		{
			name:       "plain error",
			err:        errors.New("pq: connection refused at 10.0.0.3"),
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "InternalServerError",
			wantDetail: "an unexpected error occurred", wantNoInternal: "10.0.0.3",
		},
		{
			name:       "simba error without reason",
			err:        simbaErrors.NewSimbaError(http.StatusNotFound, "user not found", errors.New("select * from users")),
			wantStatus: 404, wantTitle: "Not Found", wantReason: "NotFound",
			wantDetail: "user not found", wantNoInternal: "select * from users",
		},
		{
			name:       "simba error with reason",
			err:        simbaErrors.NewSimbaError(http.StatusUnprocessableEntity, "bad", nil).WithReason("Custom"),
			wantStatus: 422, wantTitle: "Unprocessable Entity", wantReason: "Custom", wantDetail: "bad",
		},
		{
			name:       "reason survives WithDetails",
			err:        simbaErrors.NewSimbaError(http.StatusBadRequest, "bad", nil).WithReason("Custom").WithDetails("x"),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "Custom", wantDetail: "bad",
		},
		{
			name:       "simba error with empty public message",
			err:        simbaErrors.NewSimbaError(http.StatusBadRequest, "", errors.New("secret-token")),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest",
			wantDetail: "an unexpected error occurred", wantNoInternal: "secret-token",
		},
		{
			name:       "error code bare",
			err:        codedErr{code: "TokenExpired"},
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "TokenExpired",
			wantDetail: "an unexpected error occurred", wantNoInternal: "secret-token",
		},
		{
			name:       "error code wrapped with %w",
			err:        fmt.Errorf("auth: %w", codedErr{code: "TokenExpired"}),
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "TokenExpired",
			wantDetail: "an unexpected error occurred", wantNoInternal: "auth:",
		},
		{
			name:       "error code inside simba error",
			err:        simbaErrors.NewSimbaError(http.StatusUnauthorized, "unauthorized", codedErr{code: "TokenExpired"}),
			wantStatus: 401, wantTitle: "Unauthorized", wantReason: "TokenExpired",
			wantDetail: "unauthorized", wantNoInternal: "secret-token",
		},
		{
			name: "error code wins over WithReason",
			err: simbaErrors.NewSimbaError(http.StatusUnauthorized, "unauthorized", codedErr{code: "FromCode"}).
				WithReason("FromReason"),
			wantStatus: 401, wantTitle: "Unauthorized", wantReason: "FromCode", wantDetail: "unauthorized",
		},
		{
			name: "reason of wrapped simba error is used",
			err: simbaErrors.NewSimbaError(http.StatusUnauthorized, "unauthorized",
				simbaErrors.NewSimbaError(http.StatusUnauthorized, "inner", nil).WithReason("Inner")),
			wantStatus: 401, wantTitle: "Unauthorized", wantReason: "Inner", wantDetail: "unauthorized",
		},
		{
			name:       "empty error code falls through",
			err:        codedErr{code: ""},
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "InternalServerError",
			wantDetail: "an unexpected error occurred",
		},
		{
			name:       "public message provider present",
			err:        statusErr{status: http.StatusConflict, msg: "already exists"},
			wantStatus: 409, wantTitle: "Conflict", wantReason: "Conflict",
			wantDetail: "already exists", wantNoInternal: "secret-token",
		},
		{
			name:       "public message provider wrapped",
			err:        fmt.Errorf("ctx: %w", statusErr{status: http.StatusConflict, msg: "already exists"}),
			wantStatus: 409, wantTitle: "Conflict", wantReason: "Conflict",
			wantDetail: "already exists", wantNoInternal: "ctx:",
		},
		{
			name:       "public message provider absent",
			err:        detailErr{details: nil},
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "InternalServerError",
			wantDetail: "an unexpected error occurred", wantNoInternal: "secret-token",
		},
		{
			name:       "empty public message falls through",
			err:        emptyMsgErr{},
			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "InternalServerError",
			wantDetail: "an unexpected error occurred", wantNoInternal: "secret-token",
		},
		{
			name: "details validation errors slice",
			err: simbaErrors.NewSimbaError(http.StatusBadRequest, "request validation failed", nil).
				WithReason(simbaErrors.ReasonValidation).
				WithDetails([]simbaErrors.ValidationError{{Field: "roles", Err: "bad roles"}, {Field: "name", Err: "required"}}),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "Validation", wantDetail: "request validation failed",
			wantErrors: []simbaErrors.FieldError{{Field: "roles", Detail: "bad roles"}, {Field: "name", Detail: "required"}},
		},
		{
			name: "details validation errors type",
			err: simbaErrors.NewSimbaError(http.StatusBadRequest, "request validation failed", nil).
				WithDetails(simbaErrors.ValidationErrors{{Field: "roles", Err: "bad roles"}}),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "request validation failed",
			wantErrors: []simbaErrors.FieldError{{Field: "roles", Detail: "bad roles"}},
		},
		{
			name: "details field errors",
			err: simbaErrors.NewSimbaError(http.StatusBadRequest, "request validation failed", nil).
				WithDetails([]simbaErrors.FieldError{{Field: "address.zip", Detail: "invalid"}}),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "request validation failed",
			wantErrors: []simbaErrors.FieldError{{Field: "address.zip", Detail: "invalid"}},
		},
		{
			name: "details from DetailProvider on plain error",
			err:  detailErr{details: []simbaErrors.FieldError{{Field: "a", Detail: "b"}}},

			wantStatus: 500, wantTitle: "Internal Server Error", wantReason: "InternalServerError",
			wantDetail: "an unexpected error occurred",
			wantErrors: []simbaErrors.FieldError{{Field: "a", Detail: "b"}},
		},
		{
			name: "details empty slice omitted",
			err: simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil).
				WithDetails([]simbaErrors.FieldError{}),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "x",
		},
		{
			name:       "details unrelated string dropped",
			err:        simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil).WithDetails("pq: connection refused"),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "x",
			wantNoInternal: "pq:",
		},
		{
			name:       "details unrelated map dropped",
			err:        simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil).WithDetails(map[string]string{"k": "v"}),
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "x",
		},
		{
			name:       "trace id present",
			err:        simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil),
			traceID:    "4bf92f35",
			wantStatus: 400, wantTitle: "Bad Request", wantReason: "BadRequest", wantDetail: "x",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.traceID != "" {
				req = req.WithContext(simbaContext.WithTraceID(req.Context(), tt.traceID))
			}
			w := httptest.NewRecorder()

			simbaErrors.WriteError(w, req, tt.err)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))

			var raw map[string]any
			assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &raw))

			// only known members are present
			for k := range raw {
				assert.True(t, slices.Contains(allMembers, k), "unexpected member %q", k)
			}
			for _, removed := range []string{"error", "path", "method", "requestId", "errorCode", "message", "details", "instance"} {
				_, present := raw[removed]
				assert.False(t, present, "removed member %q present", removed)
			}
			for _, required := range []string{"type", "title", "status", "detail", "reason", "timestamp"} {
				_, present := raw[required]
				assert.True(t, present, "required member %q missing", required)
			}

			assert.Equal[any](t, "about:blank", raw["type"])
			assert.Equal[any](t, tt.wantTitle, raw["title"])
			assert.Equal[any](t, float64(tt.wantStatus), raw["status"])
			assert.Equal[any](t, tt.wantDetail, raw["detail"])
			assert.Equal[any](t, tt.wantReason, raw["reason"])

			ts, ok := raw["timestamp"].(string)
			assert.True(t, ok)
			parsed, err := time.Parse(time.RFC3339Nano, ts)
			assert.NoError(t, err)
			assert.True(t, strings.HasSuffix(ts, "Z"), "timestamp not UTC: %s", ts)
			assert.True(t, time.Since(parsed) < time.Minute)

			traceID, hasTrace := raw["traceId"]
			if tt.traceID == "" {
				assert.False(t, hasTrace)
			} else {
				assert.Equal[any](t, tt.traceID, traceID)
			}

			errs, hasErrs := raw["errors"]
			if len(tt.wantErrors) == 0 {
				assert.False(t, hasErrs)
			} else {
				b, _ := json.Marshal(errs)
				var got []simbaErrors.FieldError
				assert.NoError(t, json.Unmarshal(b, &got))
				assert.Equal(t, tt.wantErrors, got)
			}

			if tt.wantNoInternal != "" {
				assert.False(t, strings.Contains(w.Body.String(), tt.wantNoInternal), "body leaks %q: %s", tt.wantNoInternal, w.Body.String())
			}
			assert.False(t, strings.Contains(w.Body.String(), "secret-token"), "body leaks secret: %s", w.Body.String())
		})
	}
}

func TestWriteError_DoesNotLeakInternalError(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	w := httptest.NewRecorder()

	simbaErrors.WriteError(w, req, errors.New("pq: connection refused at 10.0.0.3"))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	body := w.Body.String()
	for _, leaked := range []string{"pq:", "connection refused", "10.0.0.3"} {
		assert.False(t, strings.Contains(body, leaked), "body leaks %q: %s", leaked, body)
	}
}

func TestErrorResponseGolden(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 11, 28, 10, 15, 0, 0, time.UTC)

	t.Run("with errors", func(t *testing.T) {
		t.Parallel()
		resp := &simbaErrors.ErrorResponse{
			Type:      "about:blank",
			Title:     "Bad Request",
			Status:    400,
			Detail:    "request validation failed",
			Reason:    "Validation",
			Timestamp: ts,
			TraceID:   "4bf92f35",
			Errors:    []simbaErrors.FieldError{{Field: "email", Detail: "must be a valid email address"}},
		}
		b, err := json.Marshal(resp)
		assert.NoError(t, err)
		assert.Equal(t, `{"type":"about:blank","title":"Bad Request","status":400,"detail":"request validation failed",`+
			`"reason":"Validation","timestamp":"2026-11-28T10:15:00Z","traceId":"4bf92f35",`+
			`"errors":[{"field":"email","detail":"must be a valid email address"}]}`, string(b))
	})

	t.Run("without errors and trace id", func(t *testing.T) {
		t.Parallel()
		resp := &simbaErrors.ErrorResponse{
			Type:      "about:blank",
			Title:     "Not Found",
			Status:    404,
			Detail:    "not found",
			Reason:    "NotFound",
			Timestamp: ts,
			TraceID:   "",
			Errors:    nil,
		}
		b, err := json.Marshal(resp)
		assert.NoError(t, err)
		assert.Equal(t, `{"type":"about:blank","title":"Not Found","status":404,"detail":"not found",`+
			`"reason":"NotFound","timestamp":"2026-11-28T10:15:00Z"}`, string(b))
	})
}

func TestNewErrorResponseAndWriteErrorResponse(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/plain", nil)
	req = req.WithContext(simbaContext.WithTraceID(req.Context(), "abc123"))

	resp := simbaErrors.NewErrorResponse(req, http.StatusTeapot, "Teapot", "short and stout")
	assert.Equal(t, "about:blank", resp.Type)
	assert.Equal(t, "I'm a teapot", resp.Title)
	assert.Equal(t, http.StatusTeapot, resp.Status)
	assert.Equal(t, "short and stout", resp.Detail)
	assert.Equal(t, "Teapot", resp.Reason)
	assert.Equal(t, "abc123", resp.TraceID)
	assert.Equal(t, time.UTC, resp.Timestamp.Location())
	assert.Equal(t, 0, len(resp.Errors))

	same := resp.WithErrors([]simbaErrors.FieldError{{Field: "f", Detail: "d"}})
	assert.Equal(t, 1, len(same.Errors))

	w := httptest.NewRecorder()
	assert.NoError(t, simbaErrors.WriteErrorResponse(w, resp))
	assert.Equal(t, http.StatusTeapot, w.Code)
	assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))

	var got simbaErrors.ErrorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "Teapot", got.Reason)
	assert.Equal(t, "f", got.Errors[0].Field)

	t.Run("no trace id", func(t *testing.T) {
		t.Parallel()
		r := httptest.NewRequest(http.MethodGet, "/plain", nil)
		assert.Equal(t, "", simbaErrors.NewErrorResponse(r, 404, "NotFound", "nope").TraceID)
	})
}

func TestNewSimbaError(t *testing.T) {
	t.Parallel()

	err := simbaErrors.NewSimbaError(http.StatusBadRequest, "test error", errors.New("internal error"))
	assert.Equal(t, http.StatusBadRequest, err.StatusCode())
	assert.Equal(t, "test error", err.PublicMessage())
	assert.Equal(t, "internal error", err.Error())
}

func TestSimbaErrorWithDetails(t *testing.T) {
	t.Parallel()

	details := map[string]string{"field": "value"}
	err := simbaErrors.NewSimbaError(http.StatusBadRequest, "test error", nil).WithDetails(details)
	if detailsMap, ok := err.Details().(map[string]string); ok {
		assert.Equal(t, details, detailsMap)
	} else {
		t.Errorf("expected details to be of type map[string]string")
	}
}

func TestSimbaErrorWithReasonDoesNotMutate(t *testing.T) {
	t.Parallel()

	base := simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil)
	withReason := base.WithReason("R").WithDetails("d")
	assert.Equal(t, http.StatusBadRequest, withReason.StatusCode())
	assert.Equal(t, "x", withReason.PublicMessage())

	w := httptest.NewRecorder()
	simbaErrors.WriteError(w, httptest.NewRequest(http.MethodGet, "/", nil), base)
	var got simbaErrors.ErrorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "BadRequest", got.Reason)
}

func TestHandleUnexpectedError(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	simbaErrors.HandleUnexpectedError(w)

	resp := w.Result()
	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	assert.Equal(t, "application/problem+json", resp.Header.Get("Content-Type"))
}

func TestPredefinedErrors(t *testing.T) {
	t.Parallel()

	assert.Equal(t, http.StatusUnsupportedMediaType, simbaErrors.ErrInvalidContentType.StatusCode())
	assert.Equal(t, "invalid content type", simbaErrors.ErrInvalidContentType.PublicMessage())

	assert.Equal(t, http.StatusUnprocessableEntity, simbaErrors.ErrInvalidRequest.StatusCode())
	assert.Equal(t, "invalid request", simbaErrors.ErrInvalidRequest.PublicMessage())

	for _, tt := range []struct {
		err    *simbaErrors.SimbaError
		reason string
	}{
		{simbaErrors.ErrInvalidContentType, "InvalidContentType"},
		{simbaErrors.ErrInvalidRequest, "InvalidRequest"},
	} {
		w := httptest.NewRecorder()
		simbaErrors.WriteError(w, httptest.NewRequest(http.MethodGet, "/", nil), tt.err)
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, tt.reason, got.Reason)
	}
}

func TestProblemTypeBase(t *testing.T) {
	const base = "https://example.com/problems/"

	setBase := func(t *testing.T, value string) {
		t.Helper()
		simbaErrors.SetProblemTypeBase(value)
		t.Cleanup(func() { simbaErrors.SetProblemTypeBase("") })
	}

	// Not parallel: mutates package state.
	t.Run("unset yields about:blank", func(t *testing.T) {
		simbaErrors.SetProblemTypeBase("")
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, "about:blank", simbaErrors.NewErrorResponse(req, http.StatusBadRequest, "Validation", "x").Type)

		w := httptest.NewRecorder()
		simbaErrors.WriteError(w, req, simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil).WithReason("Validation"))
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "about:blank", got.Type)
	})

	t.Run("set yields base plus reason", func(t *testing.T) {
		setBase(t, base)
		req := httptest.NewRequest(http.MethodGet, "/", nil)

		assert.Equal(t, base+"Validation", simbaErrors.NewErrorResponse(req, http.StatusBadRequest, "Validation", "x").Type)

		w := httptest.NewRecorder()
		simbaErrors.WriteError(w, req, simbaErrors.NewSimbaError(http.StatusBadRequest, "x", nil).WithReason("Validation"))
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, base+"Validation", got.Type)
		assert.Equal(t, "Validation", got.Reason)
		assert.Equal(t, "Bad Request", got.Title)
	})

	t.Run("reason with dash and digits carried through", func(t *testing.T) {
		setBase(t, base)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, base+"2-40003", simbaErrors.NewErrorResponse(req, http.StatusBadRequest, "2-40003", "x").Type)
	})

	t.Run("reason is path-escaped", func(t *testing.T) {
		setBase(t, base)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, base+"user%20not%20found", simbaErrors.NewErrorResponse(req, http.StatusNotFound, "user not found", "x").Type)
		assert.Equal(t, base+"a%2Fb%3Fc", simbaErrors.NewErrorResponse(req, http.StatusNotFound, "a/b?c", "x").Type)
	})

	t.Run("base is used as given, reason appended exactly", func(t *testing.T) {
		setBase(t, "https://example.com/problems")
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, "https://example.com/problemsNotFound", simbaErrors.NewErrorResponse(req, http.StatusNotFound, "NotFound", "x").Type)
	})

	t.Run("URN base", func(t *testing.T) {
		setBase(t, "urn:example:problem:")
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, "urn:example:problem:NotFound", simbaErrors.NewErrorResponse(req, http.StatusNotFound, "NotFound", "x").Type)
	})

	t.Run("empty reason yields about:blank", func(t *testing.T) {
		setBase(t, base)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, "about:blank", simbaErrors.NewErrorResponse(req, http.StatusBadRequest, "", "x").Type)
	})

	t.Run("reset to empty restores about:blank", func(t *testing.T) {
		setBase(t, base)
		simbaErrors.SetProblemTypeBase("")
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		assert.Equal(t, "about:blank", simbaErrors.NewErrorResponse(req, http.StatusBadRequest, "Validation", "x").Type)
	})
}

// outerStatusErr implements StatusCodeProvider and wraps another error.
type outerStatusErr struct{ err error }

func (e outerStatusErr) Error() string   { return "outer: " + e.err.Error() }
func (e outerStatusErr) StatusCode() int { return http.StatusTeapot }
func (e outerStatusErr) Unwrap() error   { return e.err }

func TestWriteError_SimbaErrorStatusWinsOverOuterStatusProvider(t *testing.T) {
	t.Parallel()

	err := outerStatusErr{err: simbaErrors.NewSimbaError(http.StatusNotFound, "not found", nil)}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	simbaErrors.WriteError(rec, req, err)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestWriteError_LogsDroppedUnsupportedDetails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantLog bool
	}{
		{"unsupported details", simbaErrors.NewSimbaError(http.StatusBadRequest, "bad", nil).WithDetails(map[string]int{"a": 1}), true},
		{"supported details", simbaErrors.NewSimbaError(http.StatusBadRequest, "bad", nil).WithDetails([]simbaErrors.FieldError{{Field: "f", Detail: "d"}}), false},
		{"no details", simbaErrors.NewSimbaError(http.StatusBadRequest, "bad", nil), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf strings.Builder
			logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), simbaContext.LoggerKey, logger))

			simbaErrors.WriteError(httptest.NewRecorder(), req, tt.err)

			assert.Equal(t, tt.wantLog, strings.Contains(buf.String(), "error details dropped from response body"))
		})
	}
}

// headerCountingWriter records WriteHeader calls and can fail body writes.
type headerCountingWriter struct {
	header   http.Header
	statuses []int
	failBody bool
}

func (w *headerCountingWriter) Header() http.Header { return w.header }
func (w *headerCountingWriter) WriteHeader(s int)   { w.statuses = append(w.statuses, s) }
func (w *headerCountingWriter) Write(b []byte) (int, error) {
	if w.failBody {
		return 0, errors.New("write failed")
	}
	return len(b), nil
}

func TestWriteError_FallsBackOnlyWhenBodyWriteFails(t *testing.T) {
	t.Parallel()

	for _, fail := range []bool{false, true} {
		w := &headerCountingWriter{header: http.Header{}, failBody: fail}
		req := httptest.NewRequest(http.MethodGet, "/", nil)

		simbaErrors.WriteError(w, req, simbaErrors.NewSimbaError(http.StatusNotFound, "not found", nil))

		want := []int{http.StatusNotFound}
		if fail {
			want = append(want, http.StatusInternalServerError)
		}
		assert.True(t, slices.Equal(want, w.statuses), "fail=%v statuses=%v", fail, w.statuses)
	}
}

func TestWriteError_ReasonFromJoinedErrors(t *testing.T) {
	t.Parallel()

	err := errors.Join(errors.New("plain"), simbaErrors.NewSimbaError(http.StatusConflict, "taken", nil).WithReason("NameTaken"))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	simbaErrors.WriteError(rec, req, err)

	var body simbaErrors.ErrorResponse
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "NameTaken", body.Reason)
}
