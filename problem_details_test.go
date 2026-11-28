package simba_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sillen102/simba"
	"github.com/sillen102/simba/auth"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/settings"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

type coded struct{}

func (coded) Error() string     { return "internal: db password=hunter2" }
func (coded) ErrorCode() string { return "AccountLocked" }

type problemKind struct {
	name      string
	multipart bool
	json      bool
	authed    bool
	// mount registers the handler at POST /t/{id} which returns handlerErr from the user handler.
	mount func(app *simba.Application, handlerErr error, authHandler auth.Handler[*simbaTest.User])
}

func problemKinds() []problemKind {
	return []problemKind{
		{name: "json", json: true, mount: func(app *simba.Application, handlerErr error, _ auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.JsonHandler(func(ctx context.Context, req *models.Request[simbaTest.RequestBody, simbaTest.Params]) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}))
		}},
		{name: "auth json", json: true, authed: true, mount: func(app *simba.Application, handlerErr error, ah auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.AuthJsonHandler(func(ctx context.Context, req *models.Request[simbaTest.RequestBody, simbaTest.Params], u *simbaTest.User) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}, ah))
		}},
		{name: "multipart", multipart: true, mount: func(app *simba.Application, handlerErr error, _ auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.MultipartHandler(func(ctx context.Context, req *models.MultipartRequest[simbaTest.Params]) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}))
		}},
		{name: "auth multipart", multipart: true, authed: true, mount: func(app *simba.Application, handlerErr error, ah auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.AuthMultipartHandler(func(ctx context.Context, req *models.MultipartRequest[simbaTest.Params], u *simbaTest.User) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}, ah))
		}},
		{name: "raw body", mount: func(app *simba.Application, handlerErr error, _ auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.RawBodyHandler(func(ctx context.Context, req *models.Request[io.ReadCloser, simbaTest.Params]) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}))
		}},
		{name: "auth raw body", authed: true, mount: func(app *simba.Application, handlerErr error, ah auth.Handler[*simbaTest.User]) {
			app.Router.POST("/t/{id}", simba.AuthRawBodyHandler(func(ctx context.Context, req *models.Request[io.ReadCloser, simbaTest.Params], u *simbaTest.User) (*models.Response[models.NoBody], error) {
				return nil, handlerErr
			}, ah))
		}},
	}
}

func okAuth() auth.Handler[*simbaTest.User] {
	return auth.BearerAuthType[*simbaTest.User]{Handler: func(ctx context.Context, token string) (*simbaTest.User, error) {
		return &simbaTest.User{}, nil
	}}
}

func serve(t *testing.T, k problemKind, handlerErr error, ah auth.Handler[*simbaTest.User], req *http.Request) (*httptest.ResponseRecorder, map[string]any, simbaErrors.ErrorResponse) {
	t.Helper()
	app := simba.New()
	k.mount(app, handlerErr, ah)
	w := httptest.NewRecorder()
	app.Router.ServeHTTP(w, req)

	var raw map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	var typed simbaErrors.ErrorResponse
	_ = json.Unmarshal(w.Body.Bytes(), &typed)
	return w, raw, typed
}

func validReq(k problemKind, query string) *http.Request {
	id := uuid.NewString()
	var body io.Reader = strings.NewReader(`{"name":"x"}`)
	ct := "application/json"
	if k.multipart {
		buf := &bytes.Buffer{}
		mw := multipart.NewWriter(buf)
		_ = mw.WriteField("a", "b")
		_ = mw.Close()
		body = buf
		ct = mw.FormDataContentType()
	}
	req := httptest.NewRequest(http.MethodPost, "/t/"+id+query, body)
	req.Header.Set("Content-Type", ct)
	if k.authed {
		req.Header.Set("Authorization", "Bearer tok")
	}
	return req
}

func assertProblem(t *testing.T, w *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	assert.Equal(t, status, w.Code)
	assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
	var raw map[string]any
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &raw))
	assert.Equal[any](t, "about:blank", raw["type"])
	assert.Equal[any](t, http.StatusText(status), raw["title"])
	assert.Equal[any](t, float64(status), raw["status"])
	assert.Equal[any](t, reason, raw["reason"])
	for _, removed := range []string{"error", "path", "method", "requestId", "errorCode", "message", "details"} {
		_, ok := raw[removed]
		assert.False(t, ok, "removed member %q present", removed)
	}
}

func TestProblemDetails_ParamValidation(t *testing.T) {
	t.Parallel()
	for _, k := range problemKinds() {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			w, _, typed := serve(t, k, nil, okAuth(), validReq(k, "?page=notanumber"))
			assertProblem(t, w, http.StatusBadRequest, "Validation")
			assert.Equal(t, "request validation failed", typed.Detail)
			assert.Equal(t, 1, len(typed.Errors))
			assert.Equal(t, "page", typed.Errors[0].Field)
		})
	}
}

func TestProblemDetails_Unauthorized(t *testing.T) {
	t.Parallel()
	for _, k := range problemKinds() {
		if !k.authed {
			continue
		}
		t.Run(k.name+" missing header", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Del("Authorization")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusUnauthorized, "Unauthorized")
			assert.False(t, strings.Contains(w.Body.String(), "Authorization header"), w.Body.String())
			assert.Equal(t, "", typed.TraceID)
		})
		t.Run(k.name+" auth error code", func(t *testing.T) {
			t.Parallel()
			ah := auth.BearerAuthType[*simbaTest.User]{Handler: func(ctx context.Context, token string) (*simbaTest.User, error) {
				return nil, simbaErrors.NewSimbaError(http.StatusUnauthorized, "account locked", coded{})
			}}
			w, _, typed := serve(t, k, nil, ah, validReq(k, ""))
			assertProblem(t, w, http.StatusUnauthorized, "AccountLocked")
			assert.Equal(t, "account locked", typed.Detail)
			assert.False(t, strings.Contains(w.Body.String(), "hunter2"), w.Body.String())
		})
		t.Run(k.name+" auth error reason", func(t *testing.T) {
			t.Parallel()
			ah := auth.BearerAuthType[*simbaTest.User]{Handler: func(ctx context.Context, token string) (*simbaTest.User, error) {
				return nil, simbaErrors.NewSimbaError(http.StatusForbidden, "nope", nil).WithReason("Banned")
			}}
			w, _, _ := serve(t, k, nil, ah, validReq(k, ""))
			assertProblem(t, w, http.StatusForbidden, "Banned")
		})
	}
}

func TestProblemDetails_JSONBody(t *testing.T) {
	t.Parallel()
	for _, k := range problemKinds() {
		if !k.json {
			continue
		}
		t.Run(k.name+" wrong content type", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Set("Content-Type", "text/plain")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusUnsupportedMediaType, "InvalidContentType")
			assert.Equal(t, "invalid content type", typed.Detail)
		})
		t.Run(k.name+" undecodable body", func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/t/"+uuid.NewString(), strings.NewReader(`{"name": nope}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer tok")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "InvalidRequest")
			assert.Equal(t, 0, len(typed.Errors))
		})
		t.Run(k.name+" empty body", func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/t/"+uuid.NewString(), strings.NewReader(``))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer tok")
			w, _, _ := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "InvalidRequest")
		})
		t.Run(k.name+" truncated body", func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/t/"+uuid.NewString(), strings.NewReader(`{"name":"x"`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer tok")
			w, _, _ := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "InvalidRequest")
		})
		t.Run(k.name+" unparsable content type", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Set("Content-Type", "application/json; =bad")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "InvalidContentType")
			assert.Equal(t, 1, len(typed.Errors))
			assert.Equal(t, "Content-Type", typed.Errors[0].Field)
		})
		t.Run(k.name+" missing content type", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Del("Content-Type")
			w, _, _ := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusUnsupportedMediaType, "InvalidContentType")
		})
		t.Run(k.name+" type mismatch", func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/t/"+uuid.NewString(), strings.NewReader(`{"name":"x","age":"old"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer tok")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusUnprocessableEntity, "InvalidRequest")
			assert.Equal(t, 1, len(typed.Errors))
			assert.Equal(t, "age", typed.Errors[0].Field)
		})
		t.Run(k.name+" body validation", func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/t/"+uuid.NewString(), strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer tok")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "Validation")
			assert.Equal(t, 1, len(typed.Errors))
			assert.Equal(t, "name", typed.Errors[0].Field)
		})
	}
}

func TestProblemDetails_Multipart(t *testing.T) {
	t.Parallel()
	for _, k := range problemKinds() {
		if !k.multipart {
			continue
		}
		t.Run(k.name+" wrong content type", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Set("Content-Type", "application/json")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusUnsupportedMediaType, "InvalidContentType")
			assert.Equal(t, "invalid content type", typed.Detail)
		})
		t.Run(k.name+" missing boundary", func(t *testing.T) {
			t.Parallel()
			req := validReq(k, "")
			req.Header.Set("Content-Type", "multipart/form-data")
			w, _, typed := serve(t, k, nil, okAuth(), req)
			assertProblem(t, w, http.StatusBadRequest, "InvalidContentType")
			assert.Equal(t, 1, len(typed.Errors))
			assert.Equal(t, "Content-Type", typed.Errors[0].Field)
		})
	}
}

func TestProblemDetails_HandlerErrorsNeverLeak(t *testing.T) {
	t.Parallel()
	for _, k := range problemKinds() {
		t.Run(k.name, func(t *testing.T) {
			t.Parallel()
			w, _, typed := serve(t, k, errors.New("pq: connection refused at 10.0.0.3"), okAuth(), validReq(k, ""))
			assertProblem(t, w, http.StatusInternalServerError, "InternalServerError")
			assert.Equal(t, simbaErrors.DefaultDetail, typed.Detail)
			for _, leaked := range []string{"pq:", "connection refused", "10.0.0.3"} {
				assert.False(t, strings.Contains(w.Body.String(), leaked), "body leaks %q: %s", leaked, w.Body.String())
			}
		})
	}
}

func TestProblemDetails_RouterNotFoundAndMethodNotAllowed(t *testing.T) {
	t.Parallel()

	app := simba.New()
	app.Router.GET("/only-get", simba.JsonHandler(func(ctx context.Context, req *models.Request[models.NoBody, models.NoParams]) (*models.Response[models.NoBody], error) {
		return &models.Response[models.NoBody]{}, nil
	}))

	t.Run("not found", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
		assertProblem(t, w, http.StatusNotFound, "NotFound")
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "resource not found", got.Detail)
	})

	t.Run("method not allowed", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/only-get", nil))
		assertProblem(t, w, http.StatusMethodNotAllowed, "MethodNotAllowed")
		allow := w.Header().Get("Allow")
		assert.True(t, strings.Contains(allow, "GET"), "Allow header: %q", allow)
	})

	t.Run("matched route unaffected", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/only-get", nil))
		assert.Equal(t, http.StatusNoContent, w.Code)
	})
}

type ExportedPaging struct {
	Page int `query:"page"`
}

type ParamsWithEmbedded struct {
	ExportedPaging
	Size int `query:"size"`
}

func TestProblemDetails_EmbeddedParamValidation(t *testing.T) {
	t.Parallel()

	app := simba.New()
	app.Router.GET("/e", simba.JsonHandler(func(ctx context.Context, req *models.Request[models.NoBody, ParamsWithEmbedded]) (*models.Response[models.NoBody], error) {
		return &models.Response[models.NoBody]{}, nil
	}))

	w := httptest.NewRecorder()
	app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/e?page=abc&size=xyz", nil))

	assertProblem(t, w, http.StatusBadRequest, "Validation")
	var typed simbaErrors.ErrorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &typed))
	assert.Equal(t, 2, len(typed.Errors))
	fields := []string{typed.Errors[0].Field, typed.Errors[1].Field}
	assert.ContainsOnlyInAnyOrder(t, []string{"page", "size"}, fields)
}

func TestProblemTypeBase_Router(t *testing.T) {
	// Not parallel: mutates package state; restored in Cleanup.
	simbaErrors.SetProblemTypeBase("https://example.com/problems/")
	t.Cleanup(func() { simbaErrors.SetProblemTypeBase("") })

	app := simba.New()
	app.Router.GET("/only-get", simba.JsonHandler(func(ctx context.Context, req *models.Request[models.NoBody, models.NoParams]) (*models.Response[models.NoBody], error) {
		return &models.Response[models.NoBody]{}, nil
	}))

	t.Run("404", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "https://example.com/problems/NotFound", got.Type)
	})

	t.Run("405", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/only-get", nil))
		var got simbaErrors.ErrorResponse
		assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, "https://example.com/problems/MethodNotAllowed", got.Type)
	})
}

func TestProblemTypeBase_FromEnvironment(t *testing.T) {
	// Not parallel: mutates package state; restored in Cleanup.
	t.Cleanup(func() { simbaErrors.SetProblemTypeBase("") })

	env := func(key string) string {
		if key == "SIMBA_REQUEST_PROBLEM_TYPE_BASE" {
			return "https://example.com/problems/"
		}
		return ""
	}
	app := simba.New(settings.WithEnvGetter(env))

	w := httptest.NewRecorder()
	app.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
	var got simbaErrors.ErrorResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "https://example.com/problems/NotFound", got.Type)
}
