package simba

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"

	"github.com/swaggest/jsonschema-go"
)

type optionalState uint8

const (
	optionalOmitted optionalState = iota
	optionalNull
	optionalSet
)

// Optional is a JSON body field with three states: omitted, null and set to a value.
// Use it in PATCH bodies to tell a member the client left out from one it sent as null.
//
// The zero value is omitted. Decoding sets null for an explicit JSON null and a value otherwise;
// an omitted member is never touched. Encoding writes null for omitted and null, so give response
// fields the omitzero option to leave an omitted Optional out. The omitempty option panics at
// registration: encoding/json ignores it, and encoding/json/v2 would drop null and "" as well.
//
// Validation tags apply to the value and are skipped when the field is omitted or null. The
// notnull tag rejects an explicit null; the conditional required_* and excluded_* tags count null
// as no value. A plain required tag is refused at registration: use T for a field that must be set.
//
// The OpenAPI schema is T's schema plus null. A default tag fills an omitted field only.
//
// Optional is for JSON bodies only: params refuse it at registration, use *T there.
type Optional[T any] struct {
	value T
	state optionalState
}

// Some returns an Optional set to v.
func Some[T any](v T) Optional[T] {
	return Optional[T]{value: v, state: optionalSet}
}

// Null returns an explicit null Optional.
func Null[T any]() Optional[T] {
	return Optional[T]{state: optionalNull}
}

// IsSet reports whether the field was present, as a value or as null.
func (o Optional[T]) IsSet() bool {
	return o.state != optionalOmitted
}

// IsNull reports whether the field is an explicit null.
func (o Optional[T]) IsNull() bool {
	return o.state == optionalNull
}

// Get returns the value and whether there is one (false when omitted or null).
func (o Optional[T]) Get() (T, bool) {
	return o.value, o.state == optionalSet
}

// ValueOr returns the value, or def when omitted or null.
func (o Optional[T]) ValueOr(def T) T {
	if o.state == optionalSet {
		return o.value
	}
	return def
}

// IsZero reports whether the field is omitted, for the omitzero JSON option.
func (o Optional[T]) IsZero() bool {
	return o.state == optionalOmitted
}

// UnmarshalJSONFrom implements [json.UnmarshalerFrom]. It is only called for a present member.
func (o *Optional[T]) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	if d.PeekKind() == 'n' {
		if _, err := d.ReadToken(); err != nil {
			return err
		}
		*o = Null[T]()
		return nil
	}
	var v T
	if err := json.UnmarshalDecode(d, &v); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}

// MarshalJSONTo implements [json.MarshalerTo]: the value, or null when omitted or null.
func (o Optional[T]) MarshalJSONTo(e *jsontext.Encoder) error {
	if o.state != optionalSet {
		return e.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(e, o.value)
}

// InlineJSONSchema keeps Optional from becoming a schema component of its own.
func (Optional[T]) InlineJSONSchema() {}

// JSONSchemaOneOf makes the reflector build T's schema, see [Optional.PrepareJSONSchema].
func (Optional[T]) JSONSchemaOneOf() []any {
	return []any{*new(T), jsonNull{}}
}

// PrepareJSONSchema turns the reflected schema into T's schema plus null: type: [T, "null"] for an
// inline T, oneOf: [{$ref}, {type: null}] for a T with its own component.
func (Optional[T]) PrepareJSONSchema(s *jsonschema.Schema) error {
	inner := s.OneOf[0].TypeObject
	if inner != nil && inner.Ref == nil && inner.Type != nil {
		merged := *inner
		merged.AddType(jsonschema.Null)
		merged.ReflectType, merged.Parent = s.ReflectType, s.Parent
		*s = merged
		return nil
	}
	*s = jsonschema.Schema{OneOf: s.OneOf, ReflectType: s.ReflectType, Parent: s.Parent}
	return nil
}

// optionalValue is implemented by every Optional, for validation without knowing T.
type optionalValue interface {
	validationValue() any
	innerType() reflect.Type
	someOf(v any) any
}

// nullMarker is the type of the value an explicit null shows the validator, so notnull can tell it apart.
type nullMarker struct{}

// validationValue is what the validator sees: the value when set, a nil pointer otherwise, which
// the omitnil tag added at registration skips. Null is a *nullMarker, omitted a *T.
func (o Optional[T]) validationValue() any {
	switch o.state {
	case optionalSet:
		return o.value
	case optionalNull:
		return (*nullMarker)(nil)
	default:
		return (*T)(nil)
	}
}

func (Optional[T]) innerType() reflect.Type {
	return reflect.TypeFor[T]()
}

func (Optional[T]) someOf(v any) any {
	return Some(v.(T))
}

// jsonNull reflects to {type: null}.
type jsonNull struct{}

func (jsonNull) JSONSchema() (jsonschema.Schema, error) {
	var s jsonschema.Schema
	s.AddType(jsonschema.Null)
	return s, nil
}
