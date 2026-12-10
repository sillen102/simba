package simba

import (
	"encoding/json/v2"
	"net/http"
	"reflect"

	"github.com/sillen102/simba/logging"
	"github.com/sillen102/simba/simbaErrors"
)

// TODO: Response testing
//  1. Error response formatting
//  2. Response headers and cookies
//  3. Response compression
//  4. Response specific test cases (such as 204 when body is nil and status is 0)

// isZero reports whether a handler returned no error: a nil pointer or interface, or the zero value of a value type.
func isZero[E error](err E) bool {
	return reflect.ValueOf(&err).Elem().IsZero()
}

// writeResponse writes the response to the client.
func writeResponse[ResponseBody any](w http.ResponseWriter, r *http.Request, resp *Response[ResponseBody], err error) {
	logger := logging.From(r.Context())

	if err != nil {
		simbaErrors.WriteError(w, r, err)
		return
	}

	// Check if resp is nil
	if resp == nil {
		// Log this unexpected condition
		logger.Error("unexpected nil response")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if resp.Headers != nil {
		for key, value := range resp.Headers {
			for _, v := range value {
				w.Header().Add(key, v)
			}
		}
	}

	if resp.Cookies != nil {
		for _, cookie := range resp.Cookies {
			http.SetCookie(w, cookie)
		}
	}

	var status int
	switch {
	case resp.Status != 0:
		status = resp.Status
	case any(resp.Body) == (NoBody{}):
		status = http.StatusNoContent
	default:
		status = http.StatusOK
	}

	// Return early for No Content responses without a body
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}

	err = writeJSON(w, status, resp.Body)
	if err != nil {
		logger.Error("failed to write JSON response", "error", err)
		simbaErrors.HandleUnexpectedError(w)
		return
	}
}

// writeJSON writes v as a JSON response. It encodes before writing the header, so that an encoding
// error can still be answered with a 500.
func writeJSON(w http.ResponseWriter, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(body)
	return err
}
