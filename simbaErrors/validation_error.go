package simbaErrors

import "fmt"

// ValidationError is a failed validation of one field or parameter.
type ValidationError struct {
	Field string `json:"field"`
	Err   string `json:"error"`
}

// ValidationErrors is a list of [ValidationError].
type ValidationErrors []ValidationError

func (e ValidationError) Error() string {
	return fmt.Sprintf("Validation failed on field '%s': %s", e.Field, e.Err)
}
