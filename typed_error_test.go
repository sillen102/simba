package simba_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/models"
	"github.com/sillen102/simba/simbaTest/assert"
)

type notFoundError struct{}

func (*notFoundError) Error() string   { return "not found" }
func (*notFoundError) StatusCode() int { return http.StatusNotFound }

func TestTypedHandlerError(t *testing.T) {
	t.Parallel()

	handler := func(fail bool) simba.Handler {
		return simba.Handle(func(_ context.Context, _ *models.Request[models.NoBody, models.NoParams]) (*models.Response[models.NoBody], *notFoundError) {
			if fail {
				return nil, &notFoundError{}
			}
			return &models.Response[models.NoBody]{}, nil
		})
	}

	t.Run("typed nil is success", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler(false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusNoContent, rec.Code)
	})

	t.Run("non-nil is written", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}

type conflictError struct{ reason string }

func (e conflictError) Error() string { return e.reason }
func (conflictError) StatusCode() int { return http.StatusConflict }

func TestTypedHandlerError_ValueType(t *testing.T) {
	t.Parallel()

	handler := func(fail bool) simba.Handler {
		return simba.Handle(func(_ context.Context, _ *models.Request[models.NoBody, models.NoParams]) (*models.Response[models.NoBody], conflictError) {
			if fail {
				return nil, conflictError{reason: "Taken"}
			}
			return &models.Response[models.NoBody]{}, conflictError{}
		})
	}

	t.Run("zero value is success", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler(false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusNoContent, rec.Code)
	})

	t.Run("non-zero is written", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusConflict, rec.Code)
	})
}
