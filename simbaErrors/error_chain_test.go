package simbaErrors_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest/assert"
)

// domainErr carries status, reason and public message, like an application error type.
type domainErr struct {
	status int
	reason string
	msg    string
}

func (e domainErr) Error() string         { return "internal: secret-token" }
func (e domainErr) StatusCode() int       { return e.status }
func (e domainErr) ErrorCode() string     { return e.reason }
func (e domainErr) PublicMessage() string { return e.msg }

func TestWriteError_StatusFromErrorChain(t *testing.T) {
	t.Parallel()

	inner := domainErr{status: http.StatusNotFound, reason: "UserNotFound", msg: "user missing"}

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantReason string
		wantDetail string
	}{
		{
			name:       "wrapped with %w",
			err:        fmt.Errorf("x: %w", inner),
			wantStatus: 404, wantReason: "UserNotFound", wantDetail: "user missing",
		},
		{
			name:       "wrapped twice",
			err:        fmt.Errorf("y: %w", fmt.Errorf("x: %w", inner)),
			wantStatus: 404, wantReason: "UserNotFound", wantDetail: "user missing",
		},
		{
			name:       "joined",
			err:        errors.Join(errors.New("other"), inner),
			wantStatus: 404, wantReason: "UserNotFound", wantDetail: "user missing",
		},
		{
			name:       "outermost status provider wins",
			err:        fmt.Errorf("x: %w", errors.Join(statusErr{status: 409, msg: "outer"}, inner)),
			wantStatus: 409, wantReason: "UserNotFound", wantDetail: "outer",
		},
		{
			name:       "wrapper without any status provider stays 500",
			err:        fmt.Errorf("x: %w", errors.New("boom")),
			wantStatus: 500, wantReason: "InternalServerError", wantDetail: "an unexpected error occurred",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			simbaErrors.WriteError(rec, httptest.NewRequest(http.MethodGet, "/", nil), tt.err)

			assert.Equal(t, tt.wantStatus, rec.Code)
			var body simbaErrors.ErrorResponse
			assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tt.wantStatus, body.Status)
			assert.Equal(t, tt.wantReason, body.Reason)
			assert.Equal(t, tt.wantDetail, body.Detail)
		})
	}
}
