package simba

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/sillen102/simba/auth"
	"github.com/sillen102/simba/mimetypes"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/simbaErrors"
)

// handler serves every route registered with [Handle] or [HandleWithAuth].
type handler[Body, Params, AuthModel, ResponseBody any, E error] struct {
	call        func(ctx context.Context, req *models.Request[Body, Params], authModel AuthModel) (*models.Response[ResponseBody], E)
	fn          any                     // the user's function, read by the OpenAPI generator
	authHandler auth.Handler[AuthModel] // nil without authentication
}

// Handle registers a handler function. The type of the request body decides how the body is read:
//
//   - io.ReadCloser: the raw body, unread
//   - *multipart.Reader: a multipart/form-data reader, for the handler to process the parts itself
//   - anything else: decoded from JSON and validated (models.NoBody for no body)
//
// The error type of the function is documented in the OpenAPI spec when it implements
// [simbaErrors.ErrorDocProvider]. Its zero value (nil, or the zero struct) means success.
//
// Example:
//
//	func createUser(ctx context.Context, req *models.Request[CreateUser, models.NoParams]) (*models.Response[User], error) {
//		return &models.Response[User]{Body: User{Name: req.Body.Name}, Status: http.StatusCreated}, nil
//	}
//
//	app.Router.POST("/users", simba.Handle(createUser))
func Handle[Body, Params, ResponseBody any, E error](
	fn func(ctx context.Context, req *models.Request[Body, Params]) (*models.Response[ResponseBody], E),
) Handler {
	return handler[Body, Params, struct{}, ResponseBody, E]{
		call: func(ctx context.Context, req *models.Request[Body, Params], _ struct{}) (*models.Response[ResponseBody], E) {
			return fn(ctx, req)
		},
		fn:          fn,
		authHandler: nil,
	}
}

// HandleWithAuth is [Handle] for authenticated routes: authHandler runs first, and the authenticated model it
// returns is passed to fn.
//
// Example:
//
//	func getProfile(ctx context.Context, req *models.Request[models.NoBody, models.NoParams], user User) (*models.Response[User], error) {
//		return &models.Response[User]{Body: user}, nil
//	}
//
//	app.Router.GET("/me", simba.HandleWithAuth(getProfile, bearerAuth))
func HandleWithAuth[Body, Params, AuthModel, ResponseBody any, E error](
	fn func(ctx context.Context, req *models.Request[Body, Params], authModel AuthModel) (*models.Response[ResponseBody], E),
	authHandler auth.Handler[AuthModel],
) Handler {
	return handler[Body, Params, AuthModel, ResponseBody, E]{call: fn, fn: fn, authHandler: authHandler}
}

// ServeHTTP implements the http.Handler interface.
func (h handler[Body, Params, AuthModel, ResponseBody, E]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var authModel AuthModel
	if h.authHandler != nil {
		model, err := auth.HandleAuthRequest(h.authHandler, r)
		if err != nil {
			simbaErrors.WriteError(w, r, authError(err))
			return
		}
		authModel = model
	}

	req, err := readRequest[Body, Params](r)
	if err != nil {
		simbaErrors.WriteError(w, r, err)
		return
	}

	resp, handlerErr := h.call(r.Context(), req, authModel)
	if !isZero(handlerErr) {
		simbaErrors.WriteError(w, r, handlerErr)
		return
	}

	writeResponse(w, r, resp, nil)
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetRequestBody() any {
	switch any((*Body)(nil)).(type) {
	case *io.ReadCloser:
		var rb []byte
		return rb
	case **multipart.Reader:
		var file multipart.File
		return &file
	default:
		var rb Body
		return rb
	}
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetAccepts() string {
	if _, ok := any((*Body)(nil)).(**multipart.Reader); ok {
		return mimetypes.MultipartForm
	}
	return mimetypes.ApplicationJSON
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetParams() any {
	var p Params
	return p
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetResponseBody() any {
	var resb ResponseBody
	return resb
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetProduces() string {
	return mimetypes.ApplicationJSON
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetHandler() any {
	return h.fn
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetAuthModel() any {
	if h.authHandler == nil {
		return nil
	}
	var am AuthModel
	return am
}

func (h handler[Body, Params, AuthModel, ResponseBody, E]) GetAuthHandler() any {
	if h.authHandler == nil {
		return nil
	}
	return h.authHandler
}

// authError turns a failed authentication into a 401, unless the error carries its own status.
func authError(err error) error {
	statusCode := http.StatusUnauthorized
	if statusCoder, ok := err.(simbaErrors.StatusCodeProvider); ok {
		statusCode = statusCoder.StatusCode()
	}

	errorMessage := "unauthorized"
	if msgProvider, ok := err.(simbaErrors.PublicMessageProvider); ok {
		errorMessage = msgProvider.PublicMessage()
	}

	return simbaErrors.NewSimbaError(statusCode, errorMessage, err)
}

// readRequest reads the params and the body, the body as the type of Body says (see [Handle]).
func readRequest[Body, Params any](r *http.Request) (*models.Request[Body, Params], error) {
	var req any
	var err error
	switch any((*Body)(nil)).(type) {
	case *io.ReadCloser:
		req, err = readRawRequest[Params](r)
	case **multipart.Reader:
		req, err = readMultipartRequest[Params](r)
	default:
		return readJsonRequest[Body, Params](r)
	}
	if err != nil {
		return nil, err
	}
	// Body is io.ReadCloser or *multipart.Reader here, so the assertion holds.
	return req.(*models.Request[Body, Params]), nil
}

func readJsonRequest[Body, Params any](r *http.Request) (*models.Request[Body, Params], error) {
	params, err := ParseAndValidateParams[Params](r)
	if err != nil {
		return nil, err
	}

	var body Body
	if err := handleJsonBody(r, &body); err != nil {
		return nil, err
	}

	return &models.Request[Body, Params]{Body: body, Params: params}, nil
}

func readRawRequest[Params any](r *http.Request) (*models.Request[io.ReadCloser, Params], error) {
	params, err := ParseAndValidateParams[Params](r)
	if err != nil {
		return nil, err
	}

	return &models.Request[io.ReadCloser, Params]{Body: r.Body, Params: params}, nil
}

func readMultipartRequest[Params any](r *http.Request) (*models.Request[*multipart.Reader, Params], error) {
	contentType := r.Header.Get("Content-Type")
	if contentType == "" || !strings.HasPrefix(contentType, "multipart/form-data") {
		return nil, simbaErrors.ErrInvalidContentType
	}

	params, err := ParseAndValidateParams[Params](r)
	if err != nil {
		return nil, err
	}

	if _, mediaParams, mediaErr := mime.ParseMediaType(contentType); mediaErr != nil {
		return nil, malformedContentType("invalid media type", mediaErr)
	} else if mediaParams["boundary"] == "" {
		return nil, malformedContentType("missing multipart boundary", errors.New("missing multipart boundary"))
	}

	reader, err := r.MultipartReader()
	if err != nil {
		return nil, simbaErrors.NewSimbaError(http.StatusBadRequest, "invalid request", err).WithReason(simbaErrors.ReasonInvalidRequest)
	}

	return &models.Request[*multipart.Reader, Params]{Body: reader, Params: params}, nil
}
