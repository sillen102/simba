# Changelog

## [Unreleased]

### Added

- Handlers can return a concrete error type instead of `error`: `func(ctx, req) (*models.Response[T], GetUserError)` (value or pointer). When that type implements `simbaErrors.ErrorDocProvider`, the OpenAPI generator reads its `ErrorDocs()` from the handler signature (called on the zero value; for pointer types, on a pointer to a zero value). A zero error value (nil pointer, zero struct) means success.
- Documented failures (from the handler error type, or `openapiModels.RouteInfo.Errors`) get one response per status, a description joining the details with `; ` and one named example per reason (`simbaErrors.ErrorDoc`, `simbaErrors.ErrorDocProvider`, `openapiModels.RouteInfo.Errors`). Declared statuses replace the default responses, `@Error` comments merge into them.

### Changed

- Behaviour change for parameter and body defaults: `simba.Handle` and `simba.HandleWithAuth` now panic at route registration when a `default` tag cannot be parsed for its field (on the params or the JSON body struct), or when a `header`, `cookie`, `path` or `query` field has an unsupported type. The panic names the type and field. Previously an invalid default answered 500 at request time, and an unsupported type answered 400 only when a value was sent. `ParseAndValidateParams` called directly (e.g. from the websocket handlers) panics on its first call for that type instead.
- Parameter binding and body defaults are planned once per type (cached), so requests no longer read struct tags or re-parse the query string per field. Exported fields of an unexported embedded params struct are now bound instead of panicking.
- Behaviour change for wrapped errors: `WriteError` finds the status code with `errors.As` anywhere in the chain, so `fmt.Errorf("x: %w", err)` keeps the inner error's status instead of answering 500.

### ⚠ BREAKING CHANGES

- The six handler constructors are replaced by two: `simba.Handle(fn)` and `simba.HandleWithAuth(fn, authHandler)`. The request body type picks how the body is read: `io.ReadCloser` is the raw body, `*multipart.Reader` a multipart reader, anything else is decoded from JSON.
  - `JsonHandler`, `MultipartHandler`, `RawBodyHandler` → `Handle`; `AuthJsonHandler`, `AuthMultipartHandler`, `AuthRawBodyHandler` → `HandleWithAuth`.
  - The exported `JsonHandlerFunc`, `AuthenticatedJsonHandlerFunc`, `MultipartHandlerFunc`, `AuthenticatedMultipartHandlerFunc`, `RawBodyHandlerFunc` and `AuthenticatedRawBodyHandlerFunc` types are removed.
  - `models.MultipartRequest[P]` is removed: use `models.Request[*multipart.Reader, P]` and read `req.Body` instead of `req.Reader`.

All error responses are now RFC 9457 problem details served as `application/problem+json`. Clients and tooling that read the old body or match on `application/json` for errors must be updated.

**Removed members:** `error`, `path`, `method`, `requestId`, `errorCode`, `message`, `details`.

**New members:** `type` (`about:blank` by default, configurable per reason, see below), `title`, `detail`, `reason`, `traceId` (optional), `errors` (optional `[]FieldError` with `field` and `detail`). `status` and `timestamp` are kept. `instance` is not sent.

**New media type:** `application/problem+json` (previously `application/json`) for every error response, including the OpenAPI documentation. The schema component keeps its name, `SimbaErrorsErrorResponse`; `FieldError` is a new component.

**`reason` precedence:** `ErrorCodeProvider` anywhere in the chain (now also inside a `*SimbaError`, so an auth handler's error code is no longer lost) > `(*SimbaError).WithReason` > status text without spaces.

**`detail` precedence:** `PublicMessageProvider` anywhere in the chain > the `*SimbaError` public message > `an unexpected error occurred`.

**Security fix:** a plain error without a `PublicMessageProvider` no longer has its `err.Error()` text written to the response body. It is logged only.

**Validation details:** `WithDetails` values other than `[]validation.ValidationError`, `validation.ValidationErrors` and `[]simbaErrors.FieldError` are no longer written (logged at debug level instead). Free-text details for undecodable JSON bodies, content type problems and parameter defaults were removed; JSON type mismatches and bad multipart `Content-Type` headers now report a `FieldError`.

**Router:** unmatched paths and wrong methods now answer 404 `NotFound` / 405 `MethodNotAllowed` problem bodies (the `Allow` header is kept) instead of `text/plain`.

**Status corrections:**
- A missing or wrong media type is now answered with 415 Unsupported Media Type (was 400). A malformed `Content-Type` header (unparsable, or `multipart/form-data` without a boundary) stays 400.
- Malformed bodies are now 400 (was 422): invalid JSON syntax, an empty or truncated body, and an unreadable multipart body. 422 remains for well-formed JSON that does not fit the model (wrong type, unknown field).
- A bad parameter value in an embedded params struct is now a 400 `Validation` error with all field errors collected (was a 500 that leaked the validation text).

No other status changes.

### Added

- `simbaErrors.FieldError`, `simbaErrors.NewErrorResponse`, `(*ErrorResponse).WithErrors`, `simbaErrors.WriteErrorResponse` for writing the identical body from a plain `net/http` server.
- `(*SimbaError).WithReason`.
- `simbaErrors.Reason*` constants, `simbaErrors.DefaultDetail` and `simbaErrors.ProblemContentType`.
- `validation.ValidationErrors`.
- `simbaErrors.SetProblemTypeBase`, `settings.WithProblemTypeBase` and the `SIMBA_REQUEST_PROBLEM_TYPE_BASE` environment variable to send a per-reason problem type URI in `type` (the reason is appended to the base). The default stays `about:blank`.
- `simbaOpenapi.OpenAPIGenerator.RejectUnknownFields`.

### Fixed

- With `AllowUnknownFields` set to false, the generated OpenAPI document now declares `additionalProperties: false` on request body struct schemas and the structs nested in them, matching the 422 the runtime answers for an unknown field. A schema shared with a response body is closed there too. An explicit `additionalProperties` tag on the struct is kept. Documents generated with the default settings do not change.
