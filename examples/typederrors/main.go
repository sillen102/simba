package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/simbaErrors"
)

type Params struct {
	ID string `path:"id" validate:"required"`
}

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GetUserReason lists every failure of getUser.
type GetUserReason int

const (
	UserNotFound GetUserReason = iota + 1 // starts at 1, so the zero value means no error
	UserDeleted
)

// getUserDocs documents every GetUserReason. The exhaustive linter (check: mapliteral) fails when a reason is missing.
var getUserDocs = map[GetUserReason]simbaErrors.ErrorDoc{
	UserNotFound: {Status: http.StatusNotFound, Reason: "UserNotFound", Detail: "user does not exist"},
	UserDeleted:  {Status: http.StatusGone, Reason: "UserDeleted", Detail: "user was deleted"},
}

// GetUserError is the error type of getUser. Because the handler returns it instead of error, the OpenAPI
// generator reads ErrorDocs from the signature and documents a 404 and a 410 response for the route.
type GetUserError struct {
	Reason GetUserReason
	Cause  error
}

func (e GetUserError) Error() string         { return getUserDocs[e.Reason].Reason }
func (e GetUserError) Unwrap() error         { return e.Cause }
func (e GetUserError) StatusCode() int       { return getUserDocs[e.Reason].Status }
func (e GetUserError) ErrorCode() string     { return getUserDocs[e.Reason].Reason }
func (e GetUserError) PublicMessage() string { return getUserDocs[e.Reason].Detail }

// ErrorDocs is called on the zero value, so it must not read the receiver.
func (GetUserError) ErrorDocs() []simbaErrors.ErrorDoc {
	return slices.Collect(maps.Values(getUserDocs))
}

var errNoRows = errors.New("no rows")

func getUser(ctx context.Context, req *models.Request[models.NoBody, Params]) (*models.Response[User], GetUserError) {
	switch req.Params.ID {
	case "1":
		return &models.Response[User]{Body: User{ID: "1", Name: "Alice"}}, GetUserError{} // the zero value means success
	case "2":
		return nil, GetUserError{Reason: UserDeleted, Cause: nil}
	default:
		// The cause is logged; the client only sees reason and detail.
		return nil, GetUserError{Reason: UserNotFound, Cause: errNoRows}
	}
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	slog.SetDefault(logger)

	app := simba.Default()
	app.Router.GET("/users/{id}", simba.Handle(getUser))
	app.Start()
}
