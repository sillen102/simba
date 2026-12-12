package simbaTest_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaTest"
	"github.com/sillen102/simba/simbaTest/assert"
)

func TestNew(t *testing.T) {
	// Create a new test application
	app := simbaTest.New()

	// Add a test route
	app.Router.GET("/test", simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[[]byte], error) {
		return &simba.Response[[]byte]{Status: http.StatusOK, Body: []byte("test response")}, nil
	}))

	// Run test with the application
	app.RunTest(func() {
		// Create a test request
		resp, err := app.Client().Get(app.URL() + "/test")
		assert.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestDefault(t *testing.T) {
	// Create a new test application with default settings
	app := simbaTest.Default()

	// Add a test route
	app.Router.GET("/test", simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[[]byte], error) {
		return &simba.Response[[]byte]{Status: http.StatusOK, Body: []byte("test response")}, nil
	}))

	// Run test with the application
	app.RunTest(func() {
		// Create a test request
		resp, err := app.Client().Get(app.URL() + "/test")
		assert.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}

func TestRunTestStopsServer(t *testing.T) {
	app := simbaTest.New()

	var url string
	app.RunTest(func() { url = app.URL() })

	if resp, err := http.Get(url); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected server at %s to be closed after RunTest", url)
	}
}
