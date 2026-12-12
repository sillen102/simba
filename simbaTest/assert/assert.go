package assert

import (
	"fmt"
	"reflect"
)

// True checks if the condition is true and returns true if it is.
func True(t interface {
	Errorf(format string, args ...any)
	Helper()
}, condition bool, msgAndArgs ...any) bool {
	t.Helper()

	if condition {
		return true
	}

	message := "Expected true, got false"
	if custom, ok := customMessage(msgAndArgs); ok {
		message = custom
	}

	t.Errorf(message)
	return false
}

// False checks if the condition is false and returns true if it is.
func False(t interface {
	Errorf(format string, args ...any)
	Helper()
}, condition bool, msgAndArgs ...any) bool {
	t.Helper()

	if !condition {
		return true
	}

	message := "Expected false, got true"
	if custom, ok := customMessage(msgAndArgs); ok {
		message = custom
	}

	t.Errorf(message)
	return false
}

// Equal compares two values of the same type and returns true if they're equal.
// If they're not equal, it formats an error message and reports it through the test interface.
func Equal[T any](t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected, actual T, msgAndArgs ...any) bool {
	t.Helper()

	if reflect.DeepEqual(expected, actual) {
		return true
	}

	message := formatFailureMessage(expected, actual, msgAndArgs...)
	t.Errorf("%s", message)
	return false
}

// NotEqual compares two values of the same type and returns true if they're not equal.
// If they're equal, it formats an error message and reports it through the test interface.
func NotEqual[T any](t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected, actual T, msgAndArgs ...any) bool {
	t.Helper()

	if !reflect.DeepEqual(expected, actual) {
		return true
	}

	msg := messagePrefix(msgAndArgs)

	t.Errorf("%sExpected values to not be equal:\n%#v", msg, expected)
	return false
}

// NoError checks if the error is nil and returns true if it is.
// If the error is not nil, it formats an error message and reports it through the test interface.
func NoError(t interface {
	Errorf(format string, args ...any)
	Helper()
}, err error, msgAndArgs ...any) bool {
	t.Helper()

	if err == nil {
		return true
	}

	msg := messagePrefix(msgAndArgs)

	t.Errorf("%sExpected nil error, got: %v", msg, err)
	return false
}

// Error checks if the error is not nil and returns true if it is not.
func Error(t interface {
	Errorf(format string, args ...any)
	Helper()
}, err error, msgAndArgs ...any) bool {
	t.Helper()

	if err != nil {
		return true
	}

	msg := messagePrefix(msgAndArgs)

	t.Errorf("%sExpected non-nil error, got: nil", msg)
	return false
}

// Assert verifies that the condition is true.
// If not, it formats an error message and reports it through the test interface.
func Assert(t interface {
	Errorf(format string, args ...any)
	Helper()
}, condition bool, msgAndArgs ...any) bool {
	t.Helper()

	if condition {
		return true
	}

	message := "Assertion failed"
	if len(msgAndArgs) > 0 {
		if msgFormat, ok := msgAndArgs[0].(string); ok {
			message = formatMessage(msgFormat, msgAndArgs[1:]...)
		} else {
			message = fmt.Sprintf("Assertion failed: %+v", msgAndArgs[0])
		}
	}

	t.Errorf(message)
	return false
}

// Nil checks if the value is nil and returns true if it is.
// If the value is not nil, it formats an error message and reports it through the test interface.
func Nil(t interface {
	Errorf(format string, args ...any)
	Helper()
}, value any, msgAndArgs ...any) bool {
	t.Helper()

	if value == nil {
		return true
	}

	v := reflect.ValueOf(value)
	kind := v.Kind()

	// Handle typed nil interfaces and slices
	if (kind == reflect.Interface || kind == reflect.Slice || kind == reflect.Map ||
		kind == reflect.Chan || kind == reflect.Func || kind == reflect.Pointer) && v.IsNil() {
		return true
	}

	message := "Expected nil, got non-nil value"
	if custom, ok := customMessage(msgAndArgs); ok {
		message = custom
	}

	finalMessage := fmt.Sprintf("%s: %#v", message, value)
	t.Errorf(finalMessage)
	return false
}

// NotNil checks if the value is not nil and returns true if it is not.
// If the value is nil, it formats an error message and reports it through the test interface.
func NotNil(t interface {
	Errorf(format string, args ...any)
	Helper()
}, value any, msgAndArgs ...any) bool {
	t.Helper()

	if value != nil && (reflect.ValueOf(value).Kind() != reflect.Pointer || !reflect.ValueOf(value).IsNil()) {
		return true
	}

	message := "Expected non-nil value, got nil"
	if custom, ok := customMessage(msgAndArgs); ok {
		message = custom
	}

	t.Errorf(message)
	return false
}

// formatFailureMessage creates a descriptive failure message for unequal values.
func formatFailureMessage(expected, actual any, msgAndArgs ...any) string {
	msg := messagePrefix(msgAndArgs)

	return fmt.Sprintf("%sExpected: %#v\nActual:   %#v",
		msg,
		expected,
		actual)
}

// customMessage returns the user supplied message from msgAndArgs, if the first element is a format string.
func customMessage(msgAndArgs []any) (string, bool) {
	if len(msgAndArgs) == 0 {
		return "", false
	}
	msgFormat, ok := msgAndArgs[0].(string)
	if !ok {
		return "", false
	}
	return formatMessage(msgFormat, msgAndArgs[1:]...), true
}

// messagePrefix returns the user supplied message followed by a newline, or "" if there is none.
func messagePrefix(msgAndArgs []any) string {
	if custom, ok := customMessage(msgAndArgs); ok {
		return custom + "\n"
	}
	return ""
}

// withCustomMessage prepends the user supplied message to message as "custom (message)".
func withCustomMessage(message string, msgAndArgs []any) string {
	if custom, ok := customMessage(msgAndArgs); ok {
		return fmt.Sprintf("%s (%s)", custom, message)
	}
	return message
}

// formatMessage creates a formatted message from a format string and arguments.
func formatMessage(format string, args ...any) string {
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}
