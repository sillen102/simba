package simbaTest_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest"
)

func TestAuthFuncs(t *testing.T) {
	t.Parallel()

	basic := func(ctx context.Context, s string) (*simbaTest.User, error) {
		return simbaTest.BasicAuthFunc(ctx, s, "password")
	}
	basicBadPassword := func(ctx context.Context, s string) (*simbaTest.User, error) {
		return simbaTest.BasicAuthFunc(ctx, "user", s)
	}

	tests := []struct {
		name    string
		fn      func(context.Context, string) (*simbaTest.User, error)
		input   string
		wantErr bool
	}{
		{name: "basic ok", fn: basic, input: "user"},
		{name: "basic wrong username", fn: basic, input: "nope", wantErr: true},
		{name: "basic wrong password", fn: basicBadPassword, input: "nope", wantErr: true},
		{name: "api key ok", fn: simbaTest.ApiKeyAuthFunc, input: "valid-key"},
		{name: "api key invalid", fn: simbaTest.ApiKeyAuthFunc, input: "nope", wantErr: true},
		{name: "bearer ok", fn: simbaTest.BearerAuthFunc, input: "token"},
		{name: "bearer invalid", fn: simbaTest.BearerAuthFunc, input: "nope", wantErr: true},
		{name: "cookie ok", fn: simbaTest.SessionCookieAuthFunc, input: "valid-cookie"},
		{name: "cookie invalid", fn: simbaTest.SessionCookieAuthFunc, input: "nope", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			user, err := tt.fn(context.Background(), tt.input)

			if tt.wantErr {
				var se *simbaErrors.SimbaError
				if !errors.As(err, &se) || se.StatusCode() != http.StatusUnauthorized || user != nil {
					t.Fatalf("expected 401 and nil user, got %v, %+v", err, user)
				}
				return
			}
			want := simbaTest.User{ID: 1, Name: "John Doe", Role: "admin"}
			if err != nil || user == nil || *user != want {
				t.Fatalf("expected %+v, got %+v, %v", want, user, err)
			}
		})
	}
}
