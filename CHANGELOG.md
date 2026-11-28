# Changelog

## [Unreleased]

### ⚠ BREAKING CHANGES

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
