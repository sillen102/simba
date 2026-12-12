package simba_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/auth"
	"github.com/sillen102/simba/settings"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

func TestJsonHandler(t *testing.T) {
	t.Parallel()

	id := uuid.NewString()

	t.Run("body and params", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simbaTest.Params]) (*simba.Response[map[string]string], error) {
			assert.Equal(t, "John", req.Body.Name)
			assert.Equal(t, id, req.Params.ID.String())
			assert.Equal(t, true, req.Params.Active)
			assert.Equal(t, 0, req.Params.Page)
			assert.Equal(t, int64(10), req.Params.Size)

			return &simba.Response[map[string]string]{
				Headers: map[string][]string{"My-Header": {"header-value"}},
				Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "cookie-value"}},
				Body:    map[string]string{"message": "success"},
				Status:  http.StatusOK,
			}, nil
		}

		body := strings.NewReader(`{"name": "John"}`)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/test/%s?page=0&size=10&active=true", id), body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("name", "John")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.Handle(handler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
		assert.Equal(t, "{\"message\":\"success\"}", w.Body.String())
		assert.Equal(t, "header-value", w.Header().Get("My-Header"))
		cookie := w.Result().Cookies()[0].Value
		assert.Equal(t, "cookie-value", cookie)
	})

	t.Run("no body", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simba.NoBody, simbaTest.Params]) (*simba.Response[simba.NoBody], error) {
			return &simba.Response[simba.NoBody]{
				Headers: map[string][]string{"My-Header": {"header-value"}},
				Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "cookie-value"}},
				Status:  http.StatusNoContent,
			}, nil
		}

		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/test/%s?page=1&size=10&active=true", id), nil)
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.Handle(handler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "header-value", w.Header().Get("My-Header"))

		cookie := w.Result().Cookies()[0].Value
		assert.Equal(t, "cookie-value", cookie)
	})

	t.Run("no params", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
			return &simba.Response[simba.NoBody]{
				Headers: map[string][]string{"My-Header": {"header-value"}},
				Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "cookie-value"}},
				Status:  http.StatusNoContent,
			}, nil
		}

		body := strings.NewReader(`{"name": "John"}`)
		req := httptest.NewRequest(http.MethodPost, "/test?page=1&size=10&active=true", body) // Params should be ignored
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test", simba.Handle(handler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "header-value", w.Header().Get("My-Header"))

		cookie := w.Result().Cookies()[0].Value
		assert.Equal(t, "cookie-value", cookie)
	})

	t.Run("default values on params", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simba.NoBody, simbaTest.Params]) (*simba.Response[simba.NoBody], error) {
			assert.Equal(t, 1, req.Params.Page)         // default value
			assert.Equal(t, int64(10), req.Params.Size) // default value
			assert.Equal(t, 10.0, req.Params.Score)
			return &simba.Response[simba.NoBody]{}, nil
		}

		body := strings.NewReader(`{"name": "John"}`)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/test/%s?active=true", id), body)
		req.Header.Set("name", "John")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.Handle(handler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})

	t.Run("override default values with query params", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simba.NoBody, simbaTest.Params]) (*simba.Response[simba.NoBody], error) {
			assert.Equal(t, 5, req.Params.Page)         // overridden value
			assert.Equal(t, int64(20), req.Params.Size) // overridden value
			assert.Equal(t, 15.5, req.Params.Score)     // overridden value
			return &simba.Response[simba.NoBody]{}, nil
		}

		body := strings.NewReader(`{"name": "John"}`)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/test/%s?active=true&page=5&size=20&score=15.5", id), body)
		req.Header.Set("name", "John")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.Handle(handler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

func TestHandlerErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		method         string
		path           string
		contentType    string
		body           string
		expectedStatus int
		expectedError  string
		expectedMsg    string
	}{
		{
			name:           "missing content type",
			method:         http.MethodPost,
			path:           "/test",
			contentType:    "",
			body:           `{"test": "test"}`,
			expectedStatus: http.StatusUnsupportedMediaType,
			expectedError:  "Unsupported Media Type",
			expectedMsg:    "invalid content type",
		},
		{
			name:           "invalid json body",
			method:         http.MethodPost,
			path:           "/test",
			contentType:    "application/json",
			body:           `{"test": invalid}`,
			expectedStatus: http.StatusBadRequest,
			expectedError:  "Bad Request",
			expectedMsg:    "invalid request body",
		},
		{
			name:           "missing required field",
			method:         http.MethodPost,
			path:           "/test",
			contentType:    "application/json",
			body:           `{}`,
			expectedStatus: http.StatusUnprocessableEntity,
			expectedError:  "Unprocessable Entity",
			expectedMsg:    "request validation failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
				return &simba.Response[simba.NoBody]{Status: http.StatusOK}, nil
			}

			body := strings.NewReader(tt.body)
			req := httptest.NewRequest(tt.method, tt.path, body)
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			w := httptest.NewRecorder()

			app := simba.New()
			app.Router.POST("/test", simba.Handle(handler))
			app.Router.ServeHTTP(w, req)

			assert.Equal(t, tt.expectedStatus, w.Code)
			assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))

			var errorResponse simbaErrors.ErrorResponse
			err := json.NewDecoder(w.Body).Decode(&errorResponse)
			assert.NoError(t, err)

			assert.Equal(t, tt.expectedStatus, errorResponse.Status)
			assert.Equal(t, tt.expectedError, errorResponse.Title)
			if tt.expectedMsg != "" {
				assert.Equal(t, tt.expectedMsg, errorResponse.Detail)
			}
		})
	}
}

func TestAuthenticatedJsonHandler(t *testing.T) {
	t.Parallel()

	authFunc := func(ctx context.Context, token string) (*simbaTest.User, error) {
		assert.Equal(t, "token", token)
		return &simbaTest.User{
			ID:   1,
			Name: "John Doe",
			Role: "admin",
		}, nil
	}

	authHandler := auth.BearerAuthType[*simbaTest.User]{
		Handler: authFunc,
	}

	errorAuthFunc := func(ctx context.Context, token string) (*simbaTest.User, error) {
		return nil, errors.New("user not found")
	}

	errorAuthHandler := auth.BearerAuthType[*simbaTest.User]{
		Handler: errorAuthFunc,
	}

	customErrorAuthFunc := func(ctx context.Context, token string) (*simbaTest.User, error) {
		return nil, simbaErrors.NewSimbaError(http.StatusForbidden, "forbidden", nil)
	}

	customErrorAuthHandler := auth.BearerAuthType[*simbaTest.User]{
		Handler: customErrorAuthFunc,
	}

	id := uuid.NewString()

	t.Run("authenticated handler", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simbaTest.Params], user *simbaTest.User) (*simba.Response[simba.NoBody], error) {
			assert.Equal(t, 1, user.ID)
			assert.Equal(t, "John Doe", user.Name)
			assert.Equal(t, "admin", user.Role)

			return &simba.Response[simba.NoBody]{
				Headers: map[string][]string{"My-Header": {"header-value"}},
				Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "cookie-value"}},
				Status:  http.StatusNoContent,
			}, nil
		}

		body := strings.NewReader(`{"name": "John"}`)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/test/%s?page=1&size=10&active=true", id), body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("name", "John")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.HandleWithAuth(handler, authHandler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, "header-value", w.Header().Get("My-Header"))

		cookie := w.Result().Cookies()[0].Value
		assert.Equal(t, "cookie-value", cookie)
	})

	t.Run("auth func error", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simbaTest.Params], user *simbaTest.User) (*simba.Response[simba.NoBody], error) {
			return &simba.Response[simba.NoBody]{}, nil
		}

		body := strings.NewReader(`{"test": "test"}`)
		req := httptest.NewRequest(http.MethodPost, "/test/1", body)
		req.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.HandleWithAuth(handler, errorAuthHandler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)

		var errorResponse simbaErrors.ErrorResponse
		err := json.NewDecoder(w.Body).Decode(&errorResponse)
		assert.NoError(t, err)
		assert.Equal(t, "unauthorized", errorResponse.Detail)
	})

	t.Run("auth func returns custom error", func(t *testing.T) {
		handler := func(ctx context.Context, req *simba.Request[simbaTest.RequestBody, simbaTest.Params], user *simbaTest.User) (*simba.Response[simba.NoBody], error) {
			return &simba.Response[simba.NoBody]{}, nil
		}

		body := strings.NewReader(`{"test": "test"}`)
		req := httptest.NewRequest(http.MethodPost, "/test/1", body)
		req.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()

		logBuffer := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
		app := simba.New(settings.WithLogger(logger))
		app.Router.POST("/test/{id}", simba.HandleWithAuth(handler, customErrorAuthHandler))
		app.Router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code)

		var errorResponse simbaErrors.ErrorResponse
		err := json.NewDecoder(w.Body).Decode(&errorResponse)
		assert.NoError(t, err)
		assert.Equal(t, "forbidden", errorResponse.Detail)
	})
}

type TestRequestBody struct {
	Test string `json:"test"`
}

func TestReadJson_DisallowUnknownFields(t *testing.T) {
	t.Parallel()

	handler := func(ctx context.Context, req *simba.Request[TestRequestBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
		return &simba.Response[simba.NoBody]{Status: http.StatusOK}, nil
	}

	body := strings.NewReader(`{"test": "value", "unknown": "field"}`)
	req := httptest.NewRequest(http.MethodPost, "/test", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	logBuffer := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
	app := simba.New(settings.WithLogger(logger), settings.WithAllowUnknownFields(false))
	app.Router.POST("/test", simba.Handle(handler))
	app.Router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	var errorResponse simbaErrors.ErrorResponse
	err := json.NewDecoder(w.Body).Decode(&errorResponse)
	assert.NoError(t, err)
	assert.Equal(t, http.StatusUnprocessableEntity, errorResponse.Status)
	assert.Equal(t, "invalid request body", errorResponse.Detail)
	assert.Equal(t, "InvalidRequest", errorResponse.Reason)
	assert.Equal(t, 0, len(errorResponse.Errors))
}

type StrictAddress struct {
	Street string `json:"street"`
}

type StrictBody struct {
	Name    string            `json:"name"`
	Address StrictAddress     `json:"address"`
	Labels  map[string]string `json:"labels"`
}

type StrictOptOutBody struct {
	_    struct{} `additionalProperties:"true"`
	Name string   `json:"name"`
}

type StrictResponse struct {
	ID string `json:"id"`
}

func strictBodyHandler(_ context.Context, _ *simba.Request[StrictBody, simba.NoParams]) (*simba.Response[StrictResponse], error) {
	return &simba.Response[StrictResponse]{Status: http.StatusOK}, nil
}

type StrictOptionalAddress struct {
	Zip string `json:"zip"`
}

type StrictOptionalBody struct {
	Address simba.Optional[StrictOptionalAddress] `json:"address"`
}

func strictOptionalHandler(_ context.Context, _ *simba.Request[StrictOptionalBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
	return &simba.Response[simba.NoBody]{Status: http.StatusNoContent}, nil
}

func strictAuthBodyHandler(_ context.Context, _ *simba.Request[StrictBody, simba.NoParams], _ *simbaTest.User) (*simba.Response[StrictResponse], error) {
	return &simba.Response[StrictResponse]{Status: http.StatusOK}, nil
}

func strictOptOutHandler(_ context.Context, _ *simba.Request[StrictOptOutBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
	return &simba.Response[simba.NoBody]{Status: http.StatusNoContent}, nil
}

func strictReturnsAddressHandler(_ context.Context, _ *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[StrictAddress], error) {
	return &simba.Response[StrictAddress]{Status: http.StatusOK}, nil
}

func TestOpenAPIRequestBodyAdditionalProperties(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name               string
		allowUnknownFields bool
		register           func(r *simba.Router)
		schema             string // component name
		property           string // property of the component to check; empty checks the component itself
		expected           any    // additionalProperties value; nil means the keyword is absent
	}{
		{
			name:               "default settings leave request body open",
			allowUnknownFields: true,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaTestStrictBody",
			expected:           nil,
		},
		{
			name:               "JsonHandler request body is closed",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaTestStrictBody",
			expected:           false,
		},
		{
			name:               "AuthJsonHandler request body is closed",
			allowUnknownFields: false,
			register: func(r *simba.Router) {
				r.POST("/strict", simba.HandleWithAuth(strictAuthBodyHandler, simbaTest.BasicAuthAuthenticationHandler))
			},
			schema:   "SimbaTestStrictBody",
			expected: false,
		},
		{
			name:               "nested struct in request body is closed",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaTestStrictAddress",
			expected:           false,
		},
		{
			name:               "map property keeps its value schema",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaTestStrictBody",
			property:           "labels",
			expected:           map[string]any{"type": "string"},
		},
		{
			name:               "struct inside an Optional is closed",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.PATCH("/optional", simba.Handle(strictOptionalHandler)) },
			schema:             "SimbaTestStrictOptionalAddress",
			expected:           false,
		},
		{
			name:               "Optional property itself is left as T or null",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.PATCH("/optional", simba.Handle(strictOptionalHandler)) },
			schema:             "SimbaTestStrictOptionalBody",
			property:           "address",
			expected:           nil,
		},
		{
			name:               "explicit additionalProperties tag wins",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/opt-out", simba.Handle(strictOptOutHandler)) },
			schema:             "SimbaTestStrictOptOutBody",
			expected:           true,
		},
		{
			name:               "response-only body is left open",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaTestStrictResponse",
			expected:           nil,
		},
		{
			name:               "error response is left open",
			allowUnknownFields: false,
			register:           func(r *simba.Router) { r.POST("/strict", simba.Handle(strictBodyHandler)) },
			schema:             "SimbaErrorsErrorResponse",
			expected:           nil,
		},
		{
			name:               "type used as response before request is still closed",
			allowUnknownFields: false,
			register: func(r *simba.Router) {
				r.GET("/address", simba.Handle(strictReturnsAddressHandler))
				r.POST("/strict", simba.Handle(strictBodyHandler))
			},
			schema:   "SimbaTestStrictAddress",
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{}))
			app := simba.New(settings.WithLogger(logger), settings.WithAllowUnknownFields(tc.allowUnknownFields))
			tc.register(app.Router)
			assert.NoError(t, app.Router.GenerateOpenAPIDocumentation(t.Context(), "test", "1.0.0"))

			w := httptest.NewRecorder()
			app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, app.Settings.Docs.OpenAPIFilePath, nil))
			assert.Equal(t, http.StatusOK, w.Code)

			var doc struct {
				Components struct {
					Schemas map[string]map[string]any `json:"schemas"`
				} `json:"components"`
			}
			assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &doc))

			schema, ok := doc.Components.Schemas[tc.schema]
			assert.True(t, ok, "schema %s not found", tc.schema)
			if tc.property != "" {
				properties, _ := schema["properties"].(map[string]any)
				schema, _ = properties[tc.property].(map[string]any)
				assert.NotNil(t, schema, "property %s not found", tc.property)
			}

			assert.Equal(t, tc.expected, schema["additionalProperties"])
		})
	}
}

type DefaultBody struct {
	Name   string  `json:"name"`
	Age    int     `json:"age" default:"42"`
	Active bool    `json:"active" default:"true"`
	Score  float64 `json:"score" default:"99.5"`
}

func TestDefaultValuesOnRequestBody(t *testing.T) {
	t.Parallel()

	handler := func(ctx context.Context, req *simba.Request[DefaultBody, simba.NoParams]) (*simba.Response[map[string]any], error) {
		assert.Equal(t, "John", req.Body.Name)
		assert.Equal(t, 42, req.Body.Age)      // default value
		assert.Equal(t, true, req.Body.Active) // default value
		assert.Equal(t, 99.5, req.Body.Score)  // default value
		return &simba.Response[map[string]any]{
			Status: http.StatusOK,
		}, nil
	}

	body := strings.NewReader(`{"name": "John"}`)
	req := httptest.NewRequest(http.MethodPost, "/test-default-body", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	logBuffer := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logBuffer, &slog.HandlerOptions{}))
	app := simba.New(settings.WithLogger(logger))
	app.Router.POST("/test-default-body", simba.Handle(handler))
	app.Router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
}

func TestResponseEncodingUsesJSONv2(t *testing.T) {
	t.Parallel()

	type body struct {
		Items []string `json:"items"`
		Count int      `json:"count,omitempty"`
		HTML  string   `json:"html"`
	}

	serve := func(b body) *httptest.ResponseRecorder {
		app := simba.New(settings.WithLogger(slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))))
		app.Router.GET("/x", simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[body], error) {
			return &simba.Response[body]{Body: b}, nil
		}))
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
		return w
	}

	t.Run("v2 defaults", func(t *testing.T) {
		t.Parallel()

		w := serve(body{HTML: "<b>&</b>"})
		assert.Equal(t, http.StatusOK, w.Code)
		// nil slice is [], omitempty keeps 0, HTML characters are not escaped, no trailing newline.
		assert.Equal(t, `{"items":[],"count":0,"html":"<b>&</b>"}`, w.Body.String())
	})

	t.Run("encoding error is a 500", func(t *testing.T) {
		t.Parallel()

		w := serve(body{HTML: "\xff"})
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Equal(t, simbaErrors.ProblemContentType, w.Header().Get("Content-Type"))
	})
}
