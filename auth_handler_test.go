package simba_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

func TestBasicAuth(t *testing.T) {
	t.Parallel()

	app := simba.Default()
	app.Router.POST("/test", simba.HandleWithAuth(simbaTest.BasicAuthHandler, simbaTest.BasicAuthAuthenticationHandler))

	testCases := []struct {
		name           string
		username       string
		password       string
		expectedStatus int
	}{
		{
			name:           "valid credentials",
			username:       "user",
			password:       "password",
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "invalid credentials",
			username:       "user",
			password:       "invalid",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "missing credentials",
			username:       "",
			password:       "",
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			req.SetBasicAuth(tc.username, tc.password)

			w := httptest.NewRecorder()
			app.Router.ServeHTTP(w, req)

			resp := w.Result()
			assert.Equal(t, tc.expectedStatus, resp.StatusCode)
		})
	}
}

func TestApiKeyAuth(t *testing.T) {
	t.Parallel()

	app := simba.Default()
	app.Router.POST("/test", simba.HandleWithAuth(simbaTest.ApiKeyAuthHandler, simbaTest.ApiKeyAuthAuthenticationHandler))

	testCases := []struct {
		name           string
		apiKey         string
		expectedStatus int
	}{
		{
			name:           "valid api key",
			apiKey:         "valid-key",
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "invalid api key",
			apiKey:         "invalid-key",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "missing api key",
			apiKey:         "",
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			req.Header.Add(simbaTest.ApiKeyAuthAuthenticationHandler.GetFieldName(), tc.apiKey)

			w := httptest.NewRecorder()
			app.Router.ServeHTTP(w, req)

			resp := w.Result()
			assert.Equal(t, tc.expectedStatus, resp.StatusCode)
		})
	}
}

func TestBearerTokenAuthHandler(t *testing.T) {
	t.Parallel()

	app := simba.Default()
	app.Router.POST("/test", simba.HandleWithAuth(simbaTest.BearerTokenAuthHandler, simbaTest.BearerAuthAuthenticationHandler))

	testCases := []struct {
		name           string
		token          string
		expectedStatus int
	}{
		{
			name:           "valid token",
			token:          "Bearer token",
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "invalid token",
			token:          "Bearer invalid",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "missing token",
			token:          "",
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			req.Header.Set("Authorization", tc.token)

			w := httptest.NewRecorder()
			app.Router.ServeHTTP(w, req)

			resp := w.Result()
			assert.Equal(t, tc.expectedStatus, resp.StatusCode)
		})
	}
}

func TestSessionCookieAuthHandler(t *testing.T) {
	t.Parallel()

	app := simba.Default()
	app.Router.POST("/test", simba.HandleWithAuth(simbaTest.SessionCookieAuthHandler, simbaTest.SessionCookieAuthAuthenticationHandler))

	testCases := []struct {
		name           string
		cookieValue    string
		expectedStatus int
	}{
		{
			name:           "valid cookie",
			cookieValue:    "valid-cookie",
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "invalid cookie",
			cookieValue:    "invalid-cookie",
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "missing cookie",
			cookieValue:    "",
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			if tc.cookieValue != "" {
				req.AddCookie(&http.Cookie{Name: "session", Value: tc.cookieValue})
			}

			w := httptest.NewRecorder()
			app.Router.ServeHTTP(w, req)

			resp := w.Result()
			assert.Equal(t, tc.expectedStatus, resp.StatusCode)
		})
	}
}

func TestHandlerAuthAccessors(t *testing.T) {
	t.Parallel()

	withAuth := simba.HandleWithAuth(simbaTest.BasicAuthHandler, simbaTest.BasicAuthAuthenticationHandler)
	assert.True(t, withAuth.GetAuthHandler() != nil)
	_, isUser := withAuth.GetAuthModel().(*simbaTest.User)
	assert.True(t, isUser)

	noAuth := simba.Handle(simbaTest.TagsHandler)
	assert.True(t, noAuth.GetAuthHandler() == nil)
	assert.True(t, noAuth.GetAuthModel() == nil)
}
