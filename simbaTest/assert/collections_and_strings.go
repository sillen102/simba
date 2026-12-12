package assert

import (
	"fmt"
	"reflect"
	"strings"
)

// ContainsOnly compares two slices and returns true if they contain exactly the same elements in the same order.
// If not, it formats an error message and reports it through the test interface.
func ContainsOnly[T any](t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected, actual []T, msgAndArgs ...any) bool {
	t.Helper()

	if len(expected) != len(actual) {
		message := formatSliceFailureMessage("Slices have different lengths", expected, actual, msgAndArgs...)
		t.Errorf("%s", message)
		return false
	}

	for i := 0; i < len(expected); i++ {
		if !reflect.DeepEqual(expected[i], actual[i]) {
			message := formatSliceFailureMessage(fmt.Sprintf("Slices differ at index %d", i), expected, actual, msgAndArgs...)
			t.Errorf("%s", message)
			return false
		}
	}

	return true
}

// ContainsOnlyInAnyOrder compares two slices and returns true if they contain exactly the same elements in any order.
// If not, it formats an error message and reports it through the test interface.
func ContainsOnlyInAnyOrder[T any](t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected, actual []T, msgAndArgs ...any) bool {
	t.Helper()

	if len(expected) != len(actual) {
		message := formatSliceFailureMessage("Slices have different lengths", expected, actual, msgAndArgs...)
		t.Errorf("%s", message)
		return false
	}

	// Create a "matching" array to track which elements have been matched
	matched := make([]bool, len(actual))

	// For each element in expected, find a match in actual
	for _, expectedItem := range expected {
		found := false
		for i, actualItem := range actual {
			if !matched[i] && reflect.DeepEqual(expectedItem, actualItem) {
				matched[i] = true
				found = true
				break
			}
		}

		if !found {
			message := formatSliceFailureMessage(
				fmt.Sprintf("Element '%v' in expected was not found in actual or appears too few times", expectedItem),
				expected, actual, msgAndArgs...)
			t.Errorf("%s", message)
			return false
		}
	}

	// All elements in expected have matches in actual, and lengths are equal,
	// so the slices contain exactly the same elements in any order
	return true
}

// Contains checks if an item is present in a collection, or if a collection contains another collection.
func Contains(t interface {
	Errorf(format string, args ...any)
	Helper()
}, item any, collection any, msgAndArgs ...any) bool {
	t.Helper()

	if collection == nil {
		t.Errorf(withCustomMessage(fmt.Sprintf("Cannot check if nil contains '%v'", item), msgAndArgs))
		return false
	}

	v := reflect.ValueOf(collection)

	switch v.Kind() {
	case reflect.String:
		return containsInString(t, collection.(string), item, msgAndArgs)
	case reflect.Slice, reflect.Array:
		if isList(reflect.ValueOf(item)) {
			return containsSequence(t, v, item, msgAndArgs)
		}
		return containsElement(t, v, item, msgAndArgs)
	default:
		t.Errorf("Cannot check contains on type %T", collection)
		return false
	}
}

// reporter is the subset of testing.TB used by the assert helpers.
type reporter = interface {
	Errorf(format string, args ...any)
	Helper()
}

// isList reports whether v is a slice or an array.
func isList(v reflect.Value) bool {
	return v.Kind() == reflect.Slice || v.Kind() == reflect.Array
}

// allStrings reports whether every element of the slice or array v is a string.
func allStrings(v reflect.Value) bool {
	for i := 0; i < v.Len(); i++ {
		if _, ok := v.Index(i).Interface().(string); !ok {
			return false
		}
	}
	return true
}

// containsInString checks that str contains item, which is a string or a slice/array of strings.
func containsInString(t reporter, str string, item any, msgAndArgs []any) bool {
	t.Helper()

	if itemStr, ok := item.(string); ok {
		if strings.Contains(str, itemStr) {
			return true
		}
		t.Errorf(withCustomMessage(fmt.Sprintf("Expected '%s' to contain '%s'", str, itemStr), msgAndArgs))
		return false
	}

	itemVal := reflect.ValueOf(item)
	if !isList(itemVal) {
		t.Errorf("For string contains check, item must be a string or slice of strings")
		return false
	}

	missing := []any{}
	for i := 0; i < itemVal.Len(); i++ {
		elemStr, ok := itemVal.Index(i).Interface().(string)
		if !ok {
			t.Errorf("For string contains check, slice elements must be strings")
			return false
		}
		if !strings.Contains(str, elemStr) {
			missing = append(missing, elemStr)
		}
	}

	if len(missing) == 0 {
		return true
	}

	t.Errorf(withCustomMessage(fmt.Sprintf("Expected '%s' to contain elements %v, missing %v", str, item, missing), msgAndArgs))
	return false
}

// containsElement checks that the slice or array v contains item.
func containsElement(t reporter, v reflect.Value, item any, msgAndArgs []any) bool {
	t.Helper()

	for i := 0; i < v.Len(); i++ {
		if reflect.DeepEqual(v.Index(i).Interface(), item) {
			return true
		}
	}

	t.Errorf(withCustomMessage(fmt.Sprintf("Expected %v to contain '%v'", v.Interface(), item), msgAndArgs))
	return false
}

// containsSequence checks that the slice or array v contains the slice or array item as a consecutive sequence.
func containsSequence(t reporter, v reflect.Value, item any, msgAndArgs []any) bool {
	t.Helper()

	itemVal := reflect.ValueOf(item)
	itemLen := itemVal.Len()
	collectionLen := v.Len()
	if itemLen > collectionLen {
		t.Errorf(withCustomMessage(fmt.Sprintf("Expected %v to contain %v, but collection is shorter", v.Interface(), item), msgAndArgs))
		return false
	}

	// An empty sequence matches at offset 0.
	for i := 0; i <= collectionLen-itemLen; i++ {
		if sequenceAt(v, itemVal, i) {
			return true
		}
	}

	t.Errorf(withCustomMessage(fmt.Sprintf("Expected %v to contain sequence %v", v.Interface(), item), msgAndArgs))
	return false
}

// sequenceAt reports whether seq appears in v starting at offset.
func sequenceAt(v, seq reflect.Value, offset int) bool {
	for j := 0; j < seq.Len(); j++ {
		if !reflect.DeepEqual(v.Index(offset+j).Interface(), seq.Index(j).Interface()) {
			return false
		}
	}
	return true
}

// ContainsInAnyOrder checks if the actual slice contains all elements from the expected slice in any order.
// Extra elements in the actual slice are allowed.
func ContainsInAnyOrder[T any](t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected, actual []T, msgAndArgs ...any) bool {
	t.Helper()

	if len(expected) == 0 {
		return true
	}

	if len(actual) < len(expected) {
		message := formatSliceFailureMessage("Actual slice has fewer elements than expected", expected, actual, msgAndArgs...)
		t.Errorf("%s", message)
		return false
	}

	// For each element in expected, find and "remove" a match from actual
	// We'll use a copy of actual so we don't modify the original
	remainingActual := make([]T, len(actual))
	copy(remainingActual, actual)

	// Keep track of which items we've already matched
	matched := make([]bool, len(remainingActual))

	for _, expectedItem := range expected {
		found := false
		for i, actualItem := range remainingActual {
			if !matched[i] && reflect.DeepEqual(expectedItem, actualItem) {
				matched[i] = true
				found = true
				break
			}
		}

		if !found {
			message := formatSliceFailureMessage(
				fmt.Sprintf("Expected item '%v' not found in actual slice or appears too few times", expectedItem),
				expected, actual, msgAndArgs...)
			t.Errorf("%s", message)
			return false
		}
	}

	return true
}

// ContainsAnyOf checks if the collection contains any elements from expected.
// For slice expected vs single value collection: checks if any element from the slice equals the single value.
// For string expected vs slice of strings collection: checks if each character in expected exists in any element of collection.
// For slice of strings expected vs string collection: checks if any string from the slice is contained in the collection string.
func ContainsAnyOf(t interface {
	Errorf(format string, args ...any)
	Helper()
}, expected any, collection any, msgAndArgs ...any) bool {
	t.Helper()

	if collection == nil {
		t.Errorf(withCustomMessage(fmt.Sprintf("Cannot check if nil contains any elements from '%v'", expected), msgAndArgs))
		return false
	}

	expectedVal := reflect.ValueOf(expected)
	collectionVal := reflect.ValueOf(collection)

	// Case 1: Expected is a slice and collection is a single value
	if isList(expectedVal) && !isList(collectionVal) {
		return anyOfInValue(t, expectedVal, collection, msgAndArgs)
	}

	// Case 2: Expected is a string and collection is a slice of strings
	if expectedStr, ok := expected.(string); ok && isList(collectionVal) && allStrings(collectionVal) {
		return allCharsInSlice(t, expectedStr, collectionVal, msgAndArgs)
	}

	// Fall back to Contains for other cases
	return Contains(t, expected, collection, msgAndArgs...)
}

// anyOfInValue checks that collection (a single value) equals, or as a string contains, an element of expectedVal.
func anyOfInValue(t reporter, expectedVal reflect.Value, collection any, msgAndArgs []any) bool {
	t.Helper()

	// If collection is a string, check if any element from expected is contained in the string
	if reflect.ValueOf(collection).Kind() == reflect.String && allStrings(expectedVal) {
		collectionStr := collection.(string)
		for i := 0; i < expectedVal.Len(); i++ {
			if strings.Contains(collectionStr, expectedVal.Index(i).Interface().(string)) {
				return true
			}
		}

		t.Errorf(withCustomMessage(fmt.Sprintf("Expected string '%s' to contain at least one element from %v",
			collectionStr, expectedVal.Interface()), msgAndArgs))
		return false
	}

	// Compare each element in the slice to the collection value
	for i := 0; i < expectedVal.Len(); i++ {
		if reflect.DeepEqual(expectedVal.Index(i).Interface(), collection) {
			return true
		}
	}

	t.Errorf(withCustomMessage(fmt.Sprintf("Expected value %v to equal at least one element from %v",
		collection, expectedVal.Interface()), msgAndArgs))
	return false
}

// allCharsInSlice checks that every character of expectedStr appears in some string of collectionVal.
func allCharsInSlice(t reporter, expectedStr string, collectionVal reflect.Value, msgAndArgs []any) bool {
	t.Helper()

	missingChars := []rune{}
	for _, char := range expectedStr {
		if !anyContains(collectionVal, string(char)) {
			missingChars = append(missingChars, char)
		}
	}

	if len(missingChars) == 0 {
		return true
	}

	t.Errorf(withCustomMessage(fmt.Sprintf("Expected slice to contain all characters from '%s', missing: %v",
		expectedStr, string(missingChars)), msgAndArgs))
	return false
}

// anyContains reports whether any string in the slice or array v contains substr.
func anyContains(v reflect.Value, substr string) bool {
	for i := 0; i < v.Len(); i++ {
		if strings.Contains(v.Index(i).Interface().(string), substr) {
			return true
		}
	}
	return false
}

// NotEmpty verifies that the collection (slice, map, string, etc.) is not empty.
// If it is empty, it formats an error message and reports it through the test interface.
func NotEmpty(t interface {
	Errorf(format string, args ...any)
	Helper()
}, collection any, msgAndArgs ...any) bool {
	t.Helper()

	if collection == nil {
		message := formatEmptyMessage("nil value", msgAndArgs...)
		t.Errorf(message)
		return false
	}

	v := reflect.ValueOf(collection)

	// Handle typed nil slices, maps, etc.
	if (v.Kind() == reflect.Slice || v.Kind() == reflect.Map ||
		v.Kind() == reflect.Chan) && v.IsNil() {
		message := formatEmptyMessage(fmt.Sprintf("nil %v", v.Type()), msgAndArgs...)
		t.Errorf(message)
		return false
	}

	switch v.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map, reflect.String, reflect.Chan:
		if v.Len() > 0 {
			return true
		}
		message := formatEmptyMessage(fmt.Sprintf("empty %v", v.Type()), msgAndArgs...)
		t.Errorf(message)
		return false
	default:
		// For non-collection types, check if it's the zero value
		isZero := reflect.ValueOf(collection).IsZero()
		if !isZero {
			return true
		}
	}

	message := formatEmptyMessage(fmt.Sprintf("zero value of type %T", collection), msgAndArgs...)
	t.Errorf(message)
	return false
}

// formatSliceFailureMessage creates a descriptive failure message for unequal slices.
func formatSliceFailureMessage(reason string, expected, actual any, msgAndArgs ...any) string {
	msg := messagePrefix(msgAndArgs)

	return fmt.Sprintf("%s%s\nExpected: %#v\nActual:   %#v",
		msg,
		reason,
		expected,
		actual)
}

// formatEmptyMessage creates a descriptive message for empty values.
func formatEmptyMessage(valueDesc string, msgAndArgs ...any) string {
	if custom, ok := customMessage(msgAndArgs); ok {
		return fmt.Sprintf("%s (Got: %s)", custom, valueDesc)
	}
	return fmt.Sprintf("Expected non-empty value, got: %s", valueDesc)
}
