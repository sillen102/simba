# Simba

Simba is a type-safe HTTP router framework for Go that makes building REST APIs simple and enjoyable. It provides strong type safety through generics, clean and intuitive APIs for request handling, and generates OpenAPI (v3.1) docs automatically.

> **Telemetry Notice:** Simba never instruments requests or metrics unless you provide a telemetry provider. Wire in any provider (like OpenTelemetry) using `SetTelemetryProvider()` as demonstrated below.

## Features

- **Type-safe routing** with Go generics
- **Built-in authentication** (API key, Basic, Bearer)
- **Middleware support**
- **Strong request/response typing**
- **Automatic OpenAPI docs generation**
- **WebSocket support**

---

## Telemetry & Observability (Advanced, Optional)
Simba is telemetry-provider agnostic. To emit traces/metrics, inject any telemetry provider you like:

```go
import (
"context"
"github.com/sillen102/simba"
"github.com/sillen102/simba/telemetry"
"github.com/sillen102/simba/telemetry/config"
)

func main() {
    app := simba.Default() // or simba.New(...)

    tcfg := &config.TelemetryConfig{
        Enabled:        true,
        ServiceName:    "my-service",
        ServiceVersion: "1.0.0",
        Tracing:        config.TracingConfig{Enabled: true, Exporter: "otlp"},
        Metrics:        config.MetricsConfig{Enabled: true, Exporter: "otlp"},
    }
    prov, err := telemetry.NewOtelTelemetryProvider(context.Background(), tcfg)
    if err != nil {
        panic("Failed to create telemetry provider: " + err.Error())
    }
    app.SetTelemetryProvider(prov)

    // Advanced: Create custom spans/counters by type asserting your provider
    // otel := prov.(*telemetry.OtelTelemetryProvider)
    // meter := otel.Provider().Meter("my.custom")
    // tracer := otel.Provider().Tracer("my.custom")

    app.Start()
}
```

See [`examples/telemetry`](./examples/telemetry) for advanced provider use, custom spans and metrics. If you do not set a provider, Simba disables all.

---

## Installation

```bash
go get -u github.com/sillen102/simba
```

---

## Quick Start

```go
package main
import (
	"context"
	"fmt"
	"net/http"
	"github.com/sillen102/simba"
)

type RequestBody struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

type ResponseBody struct {
	Message string `json:"message"`
}

func handler(ctx context.Context, req *simba.Request[RequestBody, simba.NoParams]) (*simba.Response[ResponseBody], error) {
	return &simba.Response[ResponseBody]{
		Body: ResponseBody{
			Message: fmt.Sprintf("Hello %s, you are %d years old", req.Body.Name, req.Body.Age),
		},
		Status: http.StatusOK,
	}, nil
}

func main() {
	app := simba.Default()
	app.Router.POST("/users", simba.Handle(handler))
	app.Start()
}
```

---

## Parameters

Simba provides deep parameter binding and validation from path, query, headers, and cookies. Default values (`default:"val"`) and validation (`validate:"..."`) are supported via `go-playground/validator` tags.

**Simple example:**
```go
type Params struct {
    UserID    string `path:"userId"`
    Name      string `query:"name" validate:"required"`
    Age       int    `header:"age" validate:"required"`
    SessionID string `cookie:"session_id" validate:"required"`
    Page      int64  `query:"page" default:"0"`
    Size      int64  `query:"size" default:"10"`
}

func getUser(ctx context.Context, req *simba.Request[simba.NoBody, Params]) (*simba.Response[ResponseBody], error) {
    // ... handler logic
}

// Then in the router:
app.GET("/users/{userId}", simba.Handle(getUser))
```

**Advanced example:**
Handles custom types (`uuid.UUID`), booleans, floats, defaults, and OpenAPI multiline handler comments.
```go
import "github.com/google/uuid"

type Params struct {
    Name   string      `header:"name" validate:"required"`
    ID     uuid.UUID   `path:"id" validate:"required"`
    Active bool        `query:"active" validate:"required"`
    Page   int         `query:"page" validate:"omitempty,min=0" default:"1"`
    Size   int64       `query:"size" validate:"omitempty,min=0" default:"10"`
    Score  float64     `query:"score" default:"10.0"`
}

// Handler with OpenAPI docs
// This is a description of what the handler does.
// Can span multiple lines.
func handler(ctx context.Context, req *simba.Request[RequestBody, Params]) (*simba.Response[ResponseBody], error) {
    // req.Params.ID (uuid)
    // req.Params.Active (bool, parsed from query)
    // req.Params.Page (default/explicit)
    // ...
}
```

---

## Request Bodies

There are two handler constructors: `simba.Handle(fn)` and `simba.HandleWithAuth(fn, authHandler)`. The request body type in `fn`'s signature picks how the body is read:

| Body type | Read as |
|---|---|
| any struct, map, slice… | JSON, decoded and validated |
| `models.NoBody` | no body |
| `io.ReadCloser` | the raw body, unread |
| `*multipart.Reader` | a `multipart/form-data` reader; the handler processes the parts |

```go
func upload(ctx context.Context, req *models.Request[*multipart.Reader, models.NoParams]) (*models.Response[models.NoBody], error) {
    part, err := req.Body.NextPart()
    // ...
}

app.Router.POST("/upload", simba.Handle(upload))
```

---

## No Body Responses & Status Codes
To return a 204 No Content response:
```go
func noBodyHandler(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
    return &simba.Response[simba.NoBody]{}, nil // No body = 204
}
```
If you omit `Status`, Simba uses 200 for non-empty, 204 for empty bodies.

---

## Response Headers & Cookies
Set headers/cookies in the response struct:
```go
return &simba.Response[ResponseBody]{
    Headers: map[string][]string{"My-Header": {"value"}},
    Cookies: []*http.Cookie{{Name: "My-Cookie", Value: "val"}},
    Body: ...,
}
```

---

## WebSocket Support

Simba provides first-class generic WebSocket support (with middleware and optional authentication):

```go
import (
    "context"
    "github.com/sillen102/simba"
    "github.com/sillen102/simba/websocket"
    wsmw "github.com/sillen102/simba/websocket/middleware"
)

type User struct {
    ID   int
    Name string
}

// Simple bearer token authentication function
func authHandler(ctx context.Context, token string) (User, error) {
    if token == "valid-token" {
        return User{ID: 1, Name: "John Doe"}, nil
    }
    return User{}, fmt.Errorf("invalid token")
}

// Echo handler
func echoCallbacks() websocket.Callbacks[simba.NoParams] {
    return websocket.Callbacks[simba.NoParams]{
        OnConnect: func(ctx context.Context, conn *websocket.Connection, params simba.NoParams) error {
            return conn.WriteText("Connected! Send messages and I'll echo them.")
        },
        OnMessage: func(ctx context.Context, conn *websocket.Connection, data []byte) error {
            return conn.WriteText("Echo: " + string(data))
        },
    }
}

// Authenticated chat handler
func chatCallbacks() websocket.AuthCallbacks[simba.NoParams, User] {
    return websocket.AuthCallbacks[simba.NoParams, User]{
        OnConnect: func(ctx context.Context, conn *websocket.Connection, params simba.NoParams, user User) error {
            return conn.WriteText(fmt.Sprintf("Welcome %s!", user.Name))
        },
        OnMessage: func(ctx context.Context, conn *websocket.Connection, data []byte, user User) error {
            return conn.WriteText(fmt.Sprintf("[%s]: %s", user.Name, string(data)))
        },
    }
}

func main() {
    app := simba.Default()
    // Unauthenticated echo endpoint
    app.Router.GET("/ws/echo", websocket.Handler(
        echoCallbacks(),
        websocket.WithMiddleware(
            wsmw.TraceID(),
            wsmw.Logger(),
        ),
    ))
    // Authenticated chat endpoint
    bearer := simba.BearerAuth(authHandler, simba.BearerAuthConfig{
        Name: "BearerAuth", Format: "JWT", Description: "Bearer token",
    })
    app.Router.GET("/ws/chat", websocket.AuthHandler(
        chatCallbacks(),
        bearer,
        websocket.WithMiddleware(
            wsmw.TraceID(),
            wsmw.Logger(),
        ),
    ))
    app.Start()
}
```

For protocol-specific handlers such as a Centrifugal/Centrifuge endpoint, you can mount a plain `http.Handler`
without forcing REST/OpenAPI metadata:

```go
centrifugeHandler := /* your Centrifugal HTTP handler */

app := simba.Default()
app.Router.HandleHTTP(http.MethodGet, "/ws", centrifugeHandler)

// or keep using Router.GET with an adapter:
app.Router.GET("/ws", simba.HTTPHandler(centrifugeHandler))
```

---

## Error Responses

Every error Simba writes is an [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem details object, served as `application/problem+json`:

```json
{"type":"about:blank","title":"Bad Request","status":400,"detail":"request validation failed",
 "reason":"Validation","timestamp":"2026-11-28T10:15:00Z","traceId":"4bf92f35",
 "errors":[{"field":"roles","detail":"agent cannot be combined with buyer or seller"}]}
```

| Member      | Required | Value |
|-------------|----------|-------|
| `type`      | yes      | `"about:blank"` by default, or a problem type URI built from a configured base and the `reason` (see [Problem type URIs](#problem-type-uris)). |
| `title`     | yes      | `http.StatusText(status)`, never per occurrence. |
| `status`    | yes      | The HTTP status of the response. |
| `detail`    | yes      | Human-readable text that is safe to show to a client. |
| `reason`    | yes      | Machine-readable, stable code. |
| `timestamp` | yes      | UTC, RFC 3339. |
| `traceId`   | no       | The trace id Simba put in the request context, when present. |
| `errors`    | no       | `[]FieldError` (`field`, `detail`), only for validation failures. Omitted when empty. |

`field` names the input as the client sent it: a body member path (`roles`, `address.zip`, `roles[1]`) or a query/path/header parameter name.

### How `reason` and `detail` are chosen

`reason`, first match wins:

1. `ErrorCode() string` from an error implementing `simbaErrors.ErrorCodeProvider`, found anywhere in the error chain (`errors.As`), including inside a `*SimbaError`.
2. The reason set with `(*SimbaError).WithReason`.
3. The status text without spaces: `BadRequest`, `UnprocessableEntity`, `InternalServerError`, ...

`detail`, first match wins:

1. `PublicMessage() string` from an error implementing `simbaErrors.PublicMessageProvider`, found anywhere in the chain. A `*SimbaError` is one.
2. The fixed text `an unexpected error occurred`.

`err.Error()` is **never** written to the body; it is only logged. Return a `*SimbaError` (or implement the providers) to control what clients see:

```go
return nil, simbaErrors.NewSimbaError(http.StatusConflict, "email already registered", err).
    WithReason("EmailTaken")
```

`status` comes from a `*SimbaError`, else a `StatusCodeProvider`, found anywhere in the chain (`errors.As`), else 500. `errors` comes from `DetailProvider.Details()` (`(*SimbaError).WithDetails`) when the value is `[]validation.ValidationError`, `validation.ValidationErrors` or `[]simbaErrors.FieldError`. Any other details value is dropped from the body and logged at debug level.

### Typed handler errors

A handler may return a concrete error type instead of `error`. If the type implements `simbaErrors.ErrorDocProvider`, the OpenAPI generator reads the documented failures straight from the handler signature:

```go
type GetUserError struct {
    status int
    reason string
    cause  error
}

func (e GetUserError) Error() string     { return e.reason }
func (e GetUserError) Unwrap() error     { return e.cause }
func (e GetUserError) StatusCode() int   { return e.status }
func (e GetUserError) ErrorCode() string { return e.reason }

// ErrorDocs is called on the zero value: it must not read the receiver.
func (GetUserError) ErrorDocs() []simbaErrors.ErrorDoc {
    return []simbaErrors.ErrorDoc{
        {Status: http.StatusNotFound, Reason: "UserNotFound", Detail: "user does not exist"},
        {Status: http.StatusGone, Reason: "UserDeleted", Detail: "user was deleted"},
    }
}

func getUser(ctx context.Context, req *models.Request[models.NoBody, Params]) (*models.Response[User], GetUserError) {
    return nil, GetUserError{status: http.StatusNotFound, reason: "UserNotFound"}
}

app.Router.GET("/users/{id}", simba.Handle(getUser))
```

The zero value of the error type means success: return `GetUserError{}` (or a nil pointer, if the type is a pointer). Handlers returning plain `error` document only the defaults and `@Error` comments.

### Errors Simba creates itself

| Case | Status | `reason` |
|------|--------|----------|
| Missing or wrong media type | 415 | `InvalidContentType` |
| Malformed `Content-Type` header (unparsable, multipart without boundary) | 400 | `InvalidContentType` |
| Malformed body (invalid, empty or truncated JSON; unreadable multipart) | 400 | `InvalidRequest` |
| Well-formed body that does not fit the model (wrong type, unknown field) | 422 | `InvalidRequest` |
| Request/parameter validation | 400 | `Validation` |
| Missing/invalid auth | 401 | `Unauthorized`, unless the auth error supplies a code |
| No route matched | 404 | `NotFound` |
| Method not allowed | 405 | `MethodNotAllowed` (with the `Allow` header) |

### Writing the same body outside a Simba handler

```go
resp := simbaErrors.NewErrorResponse(r, http.StatusTooManyRequests, "RateLimited", "slow down").
    WithErrors([]simbaErrors.FieldError{{Field: "X-Api-Key", Detail: "quota exceeded"}})
_ = simbaErrors.WriteErrorResponse(w, resp)
```

`NewErrorResponse` fills `type`, `title`, `timestamp` and `traceId`. Unlike `simbaErrors.WriteError`, `WriteErrorResponse` does not log.

In the OpenAPI document all error responses use `application/problem+json` and the `SimbaErrorsErrorResponse` schema (with `FieldError` as its own component).

### Problem type URIs

The `type` member is `about:blank` by default. To give each error its own problem type URI, set a base. The reason is path-escaped and appended to the base exactly as given, so the base must end in the separator your URI scheme needs, such as `/` or `:`. Only path-style and URN bases are supported. Query-style bases such as `https://example.com/p?code=` are not, because `&`, `=` and `+` in a reason are not escaped. An empty reason gives `about:blank`:

```
https://example.com/problems/NotFound
https://example.com/problems/InvalidContentType
```

Set the base with the option or the environment variable:

```go
// Option
app := simba.New(settings.WithProblemTypeBase("https://example.com/problems/"))
```

```bash
# Environment variable
export SIMBA_REQUEST_PROBLEM_TYPE_BASE=https://example.com/problems/
```

You can also call `simbaErrors.SetProblemTypeBase` directly. The base is process-wide and applies to every error response, including the router's 404 and 405. `simba.New` only sets it when the setting is non-empty, so the last application created with a base wins. Leave it empty to keep `about:blank`.

---

## Logging

Simba uses `slog` for logging. With `simba.Default()`, a logger is injected into each request context. To use a custom logger:

```go
import (
    "log/slog"
    "github.com/sillen102/simba"
    "github.com/sillen102/simba/settings"
)

logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
app := simba.Default(settings.WithLogger(logger))
```
Retrieve logger in handlers:
```go
import "github.com/sillen102/simba/logging"

func handler(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[ResponseBody], error) {
    logger := logging.From(ctx)
    logger.Info("handling request")
}
```

---

## Middleware

Register standard Go http.Handler compatible middleware:
```go
func myMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // ...
        next.ServeHTTP(w, r)
    })
}

// Then in the router:
app.Router.Use(myMiddleware)
```

You can inject data into request headers in middleware and access via validated handler params:
```go
app.Router.Use(func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        r.Header.Set("X-Middleware", "123")
        next.ServeHTTP(w, r)
    })
})
```
And access:
```go
type Params struct { MiddlewareHeader string `header:"X-Middleware"` }
```

---

## Authentication (API Key, Basic, Bearer)

All Simba built-in authentication handlers use **pointer-based generics** for the user type:

### API Key Auth (Canonical Example)
```go
type User struct {
    ID   int
    Name string
    Role string
}

func authFunc(ctx context.Context, apiKey string) (*User, error) {
    if apiKey != "valid-key" {
        return nil, fmt.Errorf("invalid api key")
    }
    return &User{ID: 1, Name: "John Doe", Role: "admin"}, nil
}

authHandler := simba.APIKeyAuth[*User](authFunc, simba.APIKeyAuthConfig{
    Name: "admin", FieldName: "sessionid", In: openapi.InHeader, Description: "admin only",
})

func authenticatedHandler(ctx context.Context, req *simba.Request[simba.NoBody, struct { UserID int `path:"userId"` }], user *User) (*simba.Response[ResponseBody], error) {
    return &simba.Response[ResponseBody]{
        Body: ResponseBody{Message: fmt.Sprintf("Hello %s, you are an %s", user.Name, user.Role)},
    }, nil
}

app := simba.Default()
app.Router.GET("/users/{userId}", simba.HandleWithAuth(authenticatedHandler, authHandler))
```

### Bearer Auth
```go
func bearerAuthFunc(ctx context.Context, token string) (*User, error) { /* ... */ }

bearer := simba.BearerAuth[*User](bearerAuthFunc, simba.BearerAuthConfig{
    Name: "bearer", Format: "jwt", Description: "token",
})
```

### Basic Auth
```go
func basicAuthFunc(ctx context.Context, username, password string) (*User, error) { /* ... */ }

basic := simba.BasicAuth[*User](basicAuthFunc, simba.BasicAuthConfig{
    Name: "basic", Description: "desc",
})
```

---

## OpenAPI Documentation

Simba automatically generates a full [OpenAPI](https://spec.openapis.org/) specification at `/openapi.yml` and serves interactive documentation at `/docs` using the Scalar UI. You can customize these endpoints or disable documentation entirely via settings:

```go
app.Settings.Docs.OpenAPIPath = "/openapi.yml"      // Change OpenAPI spec path (default)
app.Settings.Docs.DocsPath = "/docs"               // Change Scalar UI path (default)
app.Settings.Docs.GenerateOpenAPIDocs = false       // Disable OpenAPI generation entirely
```

### Customizing OpenAPI Documentation

Simba generates your OpenAPI specification using handler comments:
- The package and function names define operationId and grouping.
- Use line comments above your handler function to add descriptions, summaries, and error information. Simba parses these for OpenAPI summaries/descriptions.

Example:
```go
// @ID get-user
// @Tag Users
// @Summary Get user
// @Description Get user by ID
// @Error 404 User not found
func getUser(...) {...}
```
For details, see [swaggest/openapi-go](https://github.com/swaggest/openapi-go). You do not need or use Swagger tags within Simba.

With `settings.WithAllowUnknownFields(false)`, request bodies with unknown fields are rejected, and the request body schemas (and the structs nested in them) declare `additionalProperties: false`. To keep one struct open in the document, add ``_ struct{} `additionalProperties:"true"` `` to it.

### Production Builds (Distroless / Scratch Images)

By default Simba reads handler comments from your source files at startup, which requires the sources and the Go toolchain at runtime. For images without them (distroless, scratch), generate the documentation at build time with `simba-docgen`. It writes a `simba_docs_gen.go` file into each package containing handlers, which registers the documentation when the binary starts.

Add the tool to your module (pinned in `go.mod`, same version as Simba):

```sh
go get -tool github.com/sillen102/simba/cmd/simba-docgen
```

Run it from your module root (defaults to `./...`):

```sh
go tool simba-docgen
```

Or add a `go:generate` directive and run `go generate ./...`:

```go
//go:generate go tool simba-docgen ./...
```

Commit the generated files and verify them in CI; `-check` exits with status 1 if any file is out of date:

```sh
go tool simba-docgen -check
```

Alternatively, run the generator in the build stage of a multi-stage Docker build:

```dockerfile
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go tool simba-docgen
RUN CGO_ENABLED=0 go build -o /app ./cmd/server

FROM gcr.io/distroless/static-debian12
COPY --from=build /app /app
ENTRYPOINT ["/app"]
```

Generated documentation takes precedence; handlers without it fall back to parsing source files when available.

---

## License
MIT (see LICENSE file)

---

For advanced usage, see additional folders in [`examples/`](./examples/) for:
- Observability and advanced tracing/metrics with OpenTelemetry (`examples/telemetry`)
- WebSocket (`examples/websocket`)
- Advanced parameter handling, authentication, and middleware patterns
