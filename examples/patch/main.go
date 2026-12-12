package main

import (
	"context"
	"net/http"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaErrors"
)

type User struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Nickname *string `json:"nickname"`
}

// UpdateUser is a partial update: each field may be omitted (left unchanged), null or set.
type UpdateUser struct {
	// May be omitted, but not cleared.
	Name simba.Optional[string] `json:"name" validate:"notnull,min=2"`
	// May be omitted, but not cleared.
	Email simba.Optional[string] `json:"email" validate:"notnull,email"`
	// null clears the nickname.
	Nickname simba.Optional[string] `json:"nickname" validate:"max=20"`
}

type UserParams struct {
	ID string `path:"id"`
}

// shortcut: in-memory map, not safe for concurrent requests; use a real store in production.
var users = map[string]User{"1": {ID: "1", Name: "Jane", Email: "jane@example.com"}}

func updateUser(ctx context.Context, req *simba.Request[UpdateUser, UserParams]) (*simba.Response[User], error) {
	user, ok := users[req.Params.ID]
	if !ok {
		return nil, simbaErrors.NewSimbaError(http.StatusNotFound, "user not found", nil).WithReason(simbaErrors.ReasonNotFound)
	}

	// notnull means a present name or email always has a value.
	if name, ok := req.Body.Name.Get(); ok {
		user.Name = name
	}
	if email, ok := req.Body.Email.Get(); ok {
		user.Email = email
	}
	// The nickname can be set, cleared with null, or left as it is.
	if req.Body.Nickname.IsSet() {
		user.Nickname = nil
		if nickname, ok := req.Body.Nickname.Get(); ok {
			user.Nickname = &nickname
		}
	}

	users[user.ID] = user
	return &simba.Response[User]{Body: user}, nil
}

// Try it:
//
//	curl -X PATCH localhost:9999/users/1 -H 'Content-Type: application/json' -d '{"nickname":"jj"}'
//	curl -X PATCH localhost:9999/users/1 -H 'Content-Type: application/json' -d '{"nickname":null}'
//	curl -X PATCH localhost:9999/users/1 -H 'Content-Type: application/json' -d '{"name":null}' # 422
func main() {
	app := simba.Default()
	app.Router.PATCH("/users/{id}", simba.Handle(updateUser))
	app.Start()
}
