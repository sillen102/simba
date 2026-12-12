# Simba

```text
          ,;;;;;;;;;;;;;;;;,
      ,;;;;;;;;;;;;;;;;;;;;;;;,
   ,;;;;;;;'  ^        ^  `;;;;;;;,
  ;;;;;;;'    _        _    `;;;;;;;
 ;;;;;;;     (o)      (o)     ;;;;;;;
;;;;;;;           ||           ;;;;;;;
;;;;;;;         __||__         ;;;;;;;
 ;;;;;;;       (__/\__)       ;;;;;;;
  `;;;;;;,      \____/      ,;;;;;;'
    `;;;;;;,,            ,,;;;;;;'
       `;;;;;;;;;;;;;;;;;;;;;;'
             `;;;;;;;;;;'
```

[![CI](https://github.com/sillen102/simba/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sillen102/simba/actions/workflows/ci.yml)
[![Coverage](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/sillen102/simba/badges/coverage.json&cacheSeconds=3600)](https://github.com/sillen102/simba/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/sillen102/simba.svg)](https://pkg.go.dev/github.com/sillen102/simba)
[![Go Version](https://img.shields.io/github/go-mod/go-version/sillen102/simba)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Simba is a type-safe web framework for Go. Handlers are plain functions with typed requests and responses: Simba decodes and validates the input, writes the output, and generates OpenAPI (v3.1) docs from the signatures.

```go
package main

import (
    "context"
    "fmt"

    "github.com/sillen102/simba"
)

type CreateUser struct {
    Name string `json:"name" validate:"required"`
}

type Greeting struct {
    Message string `json:"message"`
}

// Create a user
func createUser(ctx context.Context, req *simba.Request[CreateUser, simba.NoParams]) (*simba.Response[Greeting], error) {
    return &simba.Response[Greeting]{
        Body: Greeting{Message: fmt.Sprintf("Hello %s", req.Body.Name)},
    }, nil
}

func main() {
    app := simba.Default()
    app.Router.POST("/users", simba.Handle(createUser))
    app.Start() // docs at /docs, spec at /openapi.yml
}
```

## Installation

```bash
go get -u github.com/sillen102/simba
```

## Features

- Type-safe handlers with Go generics
- Request body, parameter and header binding with validation
- RFC 9457 problem details for every error
- Automatic OpenAPI docs
- Authentication (API key, Basic, Bearer)
- Standard `http.Handler` middleware
- WebSocket support
- Optional telemetry (OpenTelemetry or your own provider)

---

## Handlers

A handler takes a `*simba.Request[Body, Params]` and returns a `*simba.Response[Body]` and an error. Register it with `simba.Handle(fn)`, or `simba.HandleWithAuth(fn, authHandler)` for authenticated routes.

The request body type picks how the body is read:

| Body type | Read as |
|---|---|
| any struct, map, slice… | JSON, decoded and validated |
| `simba.NoBody` | no body |
| `io.ReadCloser` | the raw body, unread |
| `*multipart.Reader` | a `multipart/form-data` reader; the handler reads the parts |

Request and response bodies are encoded with `encoding/json/v2` and its defaults: a nil slice or map is written as `[]` or `{}`, `omitempty` only leaves out values that encode as `null`, `""`, `{}` or `[]` (use `omitzero` to leave out `0` and `false`), and HTML characters are not escaped.

The response sets the status, headers and cookies. If `Status` is omitted, Simba uses 200 when there is a body and 204 when there is none:

```go
return &simba.Response[Greeting]{
    Status:  http.StatusCreated,
    Headers: map[string][]string{"My-Header": {"value"}},
    Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "val"}},
    Body:    Greeting{Message: "hi"},
}, nil

return &simba.Response[simba.NoBody]{}, nil // 204
```

## Parameters

Params bind from path, query, headers and cookies. `default:"..."` sets defaults and `validate:"..."` validates with `go-playground/validator`. Custom types such as `uuid.UUID` are supported.

```go
type Params struct {
    ID        uuid.UUID `path:"id"`
    Name      string    `query:"name" validate:"required"`
    Active    bool      `query:"active"`
    Page      int       `query:"page" validate:"omitempty,min=0" default:"1"`
    Size      int64     `query:"size" default:"10"`
    Age       int       `header:"age"`
    SessionID string    `cookie:"session_id" validate:"required"`
}

func getUser(ctx context.Context, req *simba.Request[simba.NoBody, Params]) (*simba.Response[User], error) {
    // req.Params.ID, req.Params.Page, ...
}

app.Router.GET("/users/{id}", simba.Handle(getUser))
```

## Partial updates

A pointer field cannot tell an omitted JSON member from an explicit `null`: both leave it nil. `simba.Optional[T]` keeps three states, so a PATCH handler can apply only the fields the client sent:

```go
type UpdateUser struct {
    Name     simba.Optional[string] `json:"name" validate:"notnull,min=2"` // may be omitted, not cleared
    Nickname simba.Optional[string] `json:"nickname" validate:"max=20"`    // null clears it
}

func updateUser(ctx context.Context, req *simba.Request[UpdateUser, UserParams]) (*simba.Response[User], error) {
    if name, ok := req.Body.Name.Get(); ok { // set to a value
        user.Name = name
    }
    if req.Body.Nickname.IsNull() { // explicit null
        user.Nickname = nil
    }
    // ...
}
```

- `simba.Some(v)`, `simba.Null[T]()` and the zero value (omitted) build one; `IsSet`, `IsNull`, `Get` and `ValueOr` read it.
- Validation tags apply to the value and are skipped when the field is omitted or null. `notnull` rejects an explicit null. `required_if` and the other conditional `required_*`/`excluded_*` tags treat null as no value. A plain `required` panics at registration: use `T` for a field that must be set.
- `default:"..."` fills an omitted field, never an explicit null.
- The OpenAPI schema is `T` plus null: `type: [string, "null"]`, or `oneOf` with `{type: null}` for a struct with its own component.
- In responses, tag fields `omitzero` to leave an omitted `Optional` out. `omitempty` panics at registration, on request and response bodies: it would drop `null` and `""` too. The `omitempty` validate tag is fine and allows an empty value.
- JSON bodies only: params refuse `Optional`, use a pointer there.

See [examples/patch](examples/patch/main.go).

---

## Errors

Every error Simba writes is an [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem details object, served as `application/problem+json`:

```json
{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"request validation failed",
 "reason":"Validation","timestamp":"2026-11-28T10:15:00Z","traceId":"4bf92f35",
 "errors":[{"field":"email","detail":"must be a valid email address"}]}
```

| Member      | Value |
|-------------|-------|
| `type`      | `about:blank`, or a URI built from a configured base and the `reason` (see [Problem type URIs](#problem-type-uris)). |
| `title`     | `http.StatusText(status)`. |
| `status`    | The HTTP status. |
| `detail`    | Human-readable text, safe to show to a client. |
| `reason`    | Machine-readable, stable code. |
| `timestamp` | UTC, RFC 3339. |
| `traceId`   | Optional. The trace id in the request context. |
| `errors`    | Optional. `[]FieldError` (`field`, `detail`) for validation failures. `field` is a body path (`address.zip`, `roles[1]`) or a parameter name. |

`err.Error()` is **never** written to the body; it is only logged. To control what the client sees, return a `*SimbaError` with a reason from your own typed constants:

```go
const ReasonEmailTaken simbaErrors.Reason = "EmailTaken"

return nil, simbaErrors.NewSimbaError(http.StatusConflict, "email already registered", err).
    WithReason(ReasonEmailTaken)
```

How the members are chosen, first match wins (providers are found anywhere in the error chain with `errors.As`):

- `status`: a `*SimbaError`, a `StatusCodeProvider`, else 500.
- `reason`: an `ErrorCodeProvider`, `(*SimbaError).WithReason`, else the status text without spaces (`BadRequest`, `InternalServerError`, ...).
- `detail`: a `PublicMessageProvider` (a `*SimbaError` is one), else `an unexpected error occurred`.
- `errors`: `DetailProvider.Details()` (`(*SimbaError).WithDetails`) when it is `[]simbaErrors.ValidationError`, `simbaErrors.ValidationErrors` or `[]simbaErrors.FieldError`. Other values are logged at debug level and dropped.

### Request errors

Before your handler runs, Simba rejects a bad request following [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110#section-15.5):

| Status | When |
|--------|------|
| 400    | The body is not valid JSON, a parameter cannot be parsed or fails validation, or the `Content-Type` header is malformed. |
| 415    | The `Content-Type` header names a media type the handler does not accept. |
| 422    | The body is valid JSON but its content is invalid: a value has the wrong type or format, a field is unknown (with `settings.WithAllowUnknownFields(false)`), or the body fails validation. |

### Typed handler errors

A handler may return a concrete error type instead of `error`. If that type implements `simbaErrors.ErrorDocProvider`, its failures are documented in OpenAPI straight from the handler signature. Keep the reasons in an enum and describe them in one map, so the response and the docs cannot drift apart:

```go
type GetUserReason int

const (
    UserNotFound GetUserReason = iota + 1 // the zero value means no error
    UserDeleted
)

var getUserDocs = map[GetUserReason]simbaErrors.ErrorDoc{
    UserNotFound: {Status: http.StatusNotFound, Reason: "UserNotFound", Detail: "user does not exist"},
    UserDeleted:  {Status: http.StatusGone, Reason: "UserDeleted", Detail: "user was deleted"},
}

type GetUserError struct {
    Reason GetUserReason
    Cause  error
}

func (e GetUserError) Error() string         { return getUserDocs[e.Reason].Reason }
func (e GetUserError) Unwrap() error         { return e.Cause }
func (e GetUserError) StatusCode() int       { return getUserDocs[e.Reason].Status }
func (e GetUserError) ErrorCode() string     { return getUserDocs[e.Reason].Reason }
func (e GetUserError) PublicMessage() string { return getUserDocs[e.Reason].Detail }

// ErrorDocs is called on the zero value: it must not read the receiver.
func (GetUserError) ErrorDocs() []simbaErrors.ErrorDoc {
    return slices.Collect(maps.Values(getUserDocs))
}

func getUser(ctx context.Context, req *simba.Request[simba.NoBody, Params]) (*simba.Response[User], GetUserError) {
    user, err := db.FindUser(ctx, req.Params.ID)
    if err != nil {
        return nil, GetUserError{Reason: UserNotFound, Cause: err} // the cause is logged, never sent
    }
    return &simba.Response[User]{Body: user}, GetUserError{} // zero value = success
}
```

The zero value of the error type (or a nil pointer) means success. Runnable version: [examples/typederrors](examples/typederrors/main.go).

To fail the lint when `getUserDocs` misses a reason, enable map literal checks in [`exhaustive`](https://github.com/nishanths/exhaustive):

```yaml
# .golangci.yml
linters:
  enable: [exhaustive]
  settings:
    exhaustive:
      default-signifies-exhaustive: true
      check: [switch, mapliteral]
```

In the spec, each documented status gets one response whose description joins the details with `; ` and has one named example per reason. It replaces Simba's default response for that status, and `@Error` comments for the same status are merged in. Handlers returning plain `error` document only the defaults and `@Error` comments.

### Errors Simba creates itself

| Case | Status | `reason` |
|------|--------|----------|
| Missing or wrong media type | 415 | `InvalidContentType` |
| Malformed `Content-Type` header | 400 | `InvalidContentType` |
| Malformed body (invalid, empty or truncated JSON; unreadable multipart) | 400 | `InvalidRequest` |
| Body that does not fit the model (wrong type, unknown field) | 422 | `InvalidRequest` |
| Request/parameter validation | 400 | `Validation` |
| Missing/invalid auth | 401 | `Unauthorized`, unless the auth error supplies a code |
| No route matched | 404 | `NotFound` |
| Method not allowed | 405 | `MethodNotAllowed` (with the `Allow` header) |

### Writing the same body outside a handler

```go
resp := simbaErrors.NewErrorResponse(r, http.StatusTooManyRequests, ReasonRateLimited, "slow down")
_ = simbaErrors.WriteErrorResponse(w, resp) // does not log, unlike simbaErrors.WriteError
```

### Problem type URIs

`type` is `about:blank` by default. Set a base to get one URI per reason, such as `https://example.com/problems/NotFound`:

```go
app := simba.New(settings.WithProblemTypeBase("https://example.com/problems/"))
// or: export SIMBA_REQUEST_PROBLEM_TYPE_BASE=https://example.com/problems/
```

The reason is path-escaped and appended as is, so the base must end in its separator (`/` or `:`). Path-style and URN bases are supported, query-style bases are not. The base is process-wide (`simbaErrors.SetProblemTypeBase`) and applies to every error response, including 404 and 405.

---

## Authentication

Built-in API key, Bearer and Basic auth. The auth function returns your user type, which is passed to the handler:

```go
func authFunc(ctx context.Context, apiKey string) (*User, error) {
    if apiKey != "valid-key" {
        return nil, simbaErrors.NewSimbaError(http.StatusUnauthorized, "invalid api key", nil)
    }
    return &User{ID: 1, Name: "John Doe"}, nil
}

var authHandler = auth.APIKeyAuth[*User](authFunc, auth.APIKeyAuthConfig{
    Name: "admin", FieldName: "sessionid", In: openapi.InHeader, Description: "admin only",
})

func me(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams], user *User) (*simba.Response[User], error) {
    return &simba.Response[User]{Body: *user}, nil
}

app.Router.GET("/me", simba.HandleWithAuth(me, authHandler))
```

`auth.BearerAuth` (`func(ctx, token string)`) and `auth.BasicAuth` (`func(ctx, username, password string)`) work the same way. See [examples/authenticated](examples/authenticated/main.go).

## Middleware

Any `func(http.Handler) http.Handler` works:

```go
app.Router.Use(func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        r.Header.Set("X-Middleware", "123") // readable in handlers via `header:"X-Middleware"`
        next.ServeHTTP(w, r)
    })
})
```

## Logging

Simba uses `slog`. `simba.Default()` puts a logger in each request context:

```go
app := simba.Default(settings.WithLogger(slog.New(slog.NewTextHandler(os.Stdout, nil))))

// in a handler
logging.From(ctx).Info("handling request")
```

---

## OpenAPI

The spec is served at `/openapi.yml` and Scalar docs at `/docs`. Pick Swagger UI or Redoc instead with `settings.WithDocsUI(settings.SwaggerUI)` / `settings.Redoc`, or `SIMBA_DOCS_UI=SwaggerUI` / `Redoc` ([examples/swaggerui](examples/swaggerui/main.go)). `settings.WithMountDocsUIEndpoint(false)` turns the UI off and keeps the spec:

```go
app.Settings.Docs.OpenAPIPath = "/openapi.yml"
app.Settings.Docs.DocsPath = "/docs"
app.Settings.Docs.GenerateOpenAPIDocs = false // disable
```

Comments above a handler become its summary and description. Tags add more:

```go
// @ID get-user
// @Tag Users
// @Summary Get user
// @Description Get user by ID
// @Error 404 User not found
func getUser(...) {...}
```

With `settings.WithAllowUnknownFields(false)`, unknown body fields are rejected and request body schemas declare `additionalProperties: false`. To keep one struct open, add ``_ struct{} `additionalProperties:"true"` `` to it.

### Production builds (distroless / scratch)

Simba reads handler comments from source at startup. For images without sources, generate the docs at build time with `simba-docgen`, which writes a `simba_docs_gen.go` into each package with handlers:

```sh
go get -tool github.com/sillen102/simba/cmd/simba-docgen   # same version as Simba
go tool simba-docgen          # defaults to ./...
go tool simba-docgen -check   # in CI: exits 1 if a generated file is out of date
```

Or use `//go:generate go tool simba-docgen ./...`, or run it in the build stage of a multi-stage Docker build. Generated docs take precedence; handlers without them fall back to source parsing.

---

## WebSocket

Generic WebSocket handlers with middleware and optional auth:

```go
func echoCallbacks() websocket.Callbacks[simba.NoParams] {
    return websocket.Callbacks[simba.NoParams]{
        OnMessage: func(ctx context.Context, conn *websocket.Connection, data []byte) error {
            return conn.WriteText("Echo: " + string(data))
        },
    }
}

app.Router.GET("/ws/echo", websocket.Handler(echoCallbacks,
    websocket.WithMiddleware(wsmw.TraceID(), wsmw.Logger())))
```

Use `websocket.AuthHandler(chatCallbacks, authHandler)` with `websocket.AuthCallbacks` for authenticated connections. See [examples/websocket](examples/websocket/main.go).

To mount a plain `http.Handler` (for example a Centrifuge endpoint) without OpenAPI metadata:

```go
app.Router.HandleHTTP(http.MethodGet, "/ws", centrifugeHandler)
```

## Telemetry

Simba records no traces or metrics unless you set a provider:

```go
prov, err := telemetry.NewOtelTelemetryProvider(ctx, &config.TelemetryConfig{
    Enabled:        true,
    ServiceName:    "my-service",
    ServiceVersion: "1.0.0",
    Tracing:        config.TracingConfig{Enabled: true, Exporter: "otlp"},
    Metrics:        config.MetricsConfig{Enabled: true, Exporter: "otlp"},
})
if err != nil {
    panic(err)
}
app.SetTelemetryProvider(prov)
```

See [examples/telemetry](examples/telemetry) for custom spans and metrics.

---

## License

MIT (see [LICENSE](LICENSE)).
