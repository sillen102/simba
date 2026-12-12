package auth_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sillen102/simba/auth"
	"github.com/sillen102/simba/simbaErrors"
)

type creds struct {
	username, password, key string
}

func basicHandler() auth.Handler[creds] {
	return auth.BasicAuth(func(_ context.Context, username, password string) (creds, error) {
		return creds{username: username, password: password}, nil
	}, auth.BasicAuthConfig{})
}

func keyHandler() auth.Handler[creds] {
	return auth.APIKeyAuth(func(_ context.Context, apiKey string) (creds, error) {
		return creds{key: apiKey}, nil
	}, auth.APIKeyAuthConfig{FieldName: "X-Api-Key"})
}

func bearerHandler() auth.Handler[creds] {
	return auth.BearerAuth(func(_ context.Context, token string) (creds, error) {
		return creds{key: token}, nil
	}, auth.BearerAuthConfig{})
}

func cookieHandler() auth.Handler[creds] {
	return auth.SessionCookieAuth(func(_ context.Context, cookie string) (creds, error) {
		return creds{key: cookie}, nil
	}, auth.SessionCookieAuthConfig[creds]{CookieName: "session"})
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestHandleAuthRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler auth.Handler[creds]
		header  http.Header
		cookie  *http.Cookie
		want    creds
		wantErr bool
	}{
		{name: "basic ok", handler: basicHandler(), header: http.Header{"Authorization": {"Basic " + b64("user:pa:ss")}}, want: creds{username: "user", password: "pa:ss"}},
		{name: "basic missing header", handler: basicHandler(), wantErr: true},
		{name: "basic wrong scheme", handler: basicHandler(), header: http.Header{"Authorization": {"Bearer " + b64("user:pass")}}, wantErr: true},
		{name: "basic bad base64", handler: basicHandler(), header: http.Header{"Authorization": {"Basic !!!"}}, wantErr: true},
		{name: "basic no colon", handler: basicHandler(), header: http.Header{"Authorization": {"Basic " + b64("userpass")}}, wantErr: true},
		{name: "api key ok", handler: keyHandler(), header: http.Header{"X-Api-Key": {"k"}}, want: creds{key: "k"}},
		{name: "api key missing", handler: keyHandler(), wantErr: true},
		{name: "bearer ok", handler: bearerHandler(), header: http.Header{"Authorization": {"Bearer tok"}}, want: creds{key: "tok"}},
		{name: "bearer missing header", handler: bearerHandler(), wantErr: true},
		{name: "bearer wrong scheme", handler: bearerHandler(), header: http.Header{"Authorization": {"Basic tok"}}, wantErr: true},
		{name: "bearer empty token", handler: bearerHandler(), header: http.Header{"Authorization": {"Bearer "}}, wantErr: true},
		{name: "cookie ok", handler: cookieHandler(), cookie: &http.Cookie{Name: "session", Value: "abc"}, want: creds{key: "abc"}},
		{name: "cookie missing", handler: cookieHandler(), cookie: &http.Cookie{Name: "other", Value: "abc"}, wantErr: true},
		{name: "cookie empty", handler: cookieHandler(), cookie: &http.Cookie{Name: "session", Value: ""}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequest(http.MethodGet, "/", nil)
			for k, v := range tt.header {
				r.Header[k] = v
			}
			if tt.cookie != nil {
				r.AddCookie(tt.cookie)
			}

			got, err := auth.HandleAuthRequest(tt.handler, r)

			if !tt.wantErr {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tt.want {
					t.Fatalf("got %+v, want %+v", got, tt.want)
				}
				return
			}

			var se *simbaErrors.SimbaError
			if !errors.As(err, &se) || se.StatusCode() != http.StatusUnauthorized {
				t.Fatalf("expected 401 SimbaError, got %v", err)
			}
			if got != (creds{}) {
				t.Fatalf("expected zero model on error, got %+v", got)
			}
		})
	}
}
