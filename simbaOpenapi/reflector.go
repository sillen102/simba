package simbaOpenapi

import (
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/sillen102/simba/simbaOpenapi/openapiModels"
)

const MIN = "min"
const MAX = "max"

// GetReflector creates a new OpenAPI reflector with custom options.
func GetReflector() (*openapi31.Reflector, error) {
	r := openapi31.NewReflector()
	r.DefaultOptions = append(r.DefaultOptions, jsonschema.InterceptProp(func(params jsonschema.InterceptPropParams) error {
		if !params.Processed {
			return nil
		}

		if v, ok := params.Field.Tag.Lookup("validate"); ok {
			if hasTag(v, "required") {
				setIsRequired(params)
			}

			if hasTag(v, "notnull") {
				removeNull(params.PropertySchema)
			}

			if hasTag(v, MIN) {
				err := setMinProperty(params, v)
				if err != nil {
					return err
				}
			}

			if hasTag(v, MAX) {
				err := setMaxProperty(params, v)
				if err != nil {
					return err
				}
			}
		}

		return nil
	}))
	return r, nil
}

// hasTag reports whether the validate tag v has the tag name, with or without a parameter.
func hasTag(v, name string) bool {
	for part := range strings.SplitSeq(v, ",") {
		if p, _, _ := strings.Cut(part, "="); p == name {
			return true
		}
	}
	return false
}

func setIsRequired(params jsonschema.InterceptPropParams) {
	params.ParentSchema.Required = append(params.ParentSchema.Required, params.Name)
}

// removeNull drops null from a property schema: from its type, or the {type: null} branch of its oneOf
// (an Optional of a schema component).
func removeNull(s *jsonschema.Schema) {
	if s.Type != nil {
		s.RemoveType(jsonschema.Null)
	}
	oneOf := s.OneOf[:0]
	for _, branch := range s.OneOf {
		if t := branch.TypeObject; t == nil || t.Type == nil || t.Type.SimpleTypes == nil || *t.Type.SimpleTypes != jsonschema.Null {
			oneOf = append(oneOf, branch)
		}
	}
	s.OneOf = oneOf
	if len(oneOf) == 1 && oneOf[0].TypeObject != nil && oneOf[0].TypeObject.Ref != nil {
		s.Ref, s.OneOf = oneOf[0].TypeObject.Ref, nil
	}
}

func setMinProperty(params jsonschema.InterceptPropParams, v string) error {
	switch t, ok := simpleType(params); {
	case ok:
		switch t {
		case jsonschema.String:
			val, err := parseTagInt(v, MIN)
			if err != nil {
				return err
			}
			params.PropertySchema.MinLength = val
			return nil
		case jsonschema.Array:
			val, err := parseTagInt(v, MIN)
			if err != nil {
				return err
			}
			params.PropertySchema.MinItems = val
			return nil
		case jsonschema.Number, jsonschema.Integer:
			val, err := parseTagFloat(v, MIN)
			if err != nil {
				return err
			}
			params.PropertySchema.Minimum = &val
			return nil
		case jsonschema.Boolean, jsonschema.Null, jsonschema.Object:
			return nil
		}
	default:
		val, err := parseTagFloat(v, MIN)
		if err != nil {
			return err
		}
		params.PropertySchema.Minimum = &val
		return nil
	}

	return nil
}

func setMaxProperty(params jsonschema.InterceptPropParams, v string) error {
	switch t, ok := simpleType(params); {
	case ok:
		switch t {
		case jsonschema.String:
			val, err := parseTagInt(v, MAX)
			if err != nil {
				return err
			}
			params.PropertySchema.MaxLength = &val
			return nil
		case jsonschema.Array:
			val, err := parseTagInt(v, MAX)
			if err != nil {
				return err
			}
			params.PropertySchema.MaxItems = &val
			return nil
		case jsonschema.Number, jsonschema.Integer:
			val, err := parseTagFloat(v, MAX)
			if err != nil {
				return err
			}
			params.PropertySchema.Maximum = &val
			return nil
		case jsonschema.Boolean, jsonschema.Null, jsonschema.Object:
			return nil
		}
	default:
		val, err := parseTagFloat(v, MAX)
		if err != nil {
			return err
		}
		params.PropertySchema.Maximum = &val
		return nil
	}

	return nil
}

// simpleType returns the type of a property schema, ignoring null: string for [string, null].
func simpleType(params jsonschema.InterceptPropParams) (jsonschema.SimpleType, bool) {
	t := params.PropertySchema.Type
	if t == nil {
		return "", false
	}
	if t.SimpleTypes != nil {
		return *t.SimpleTypes, true
	}
	for _, st := range t.SliceOfSimpleTypeValues {
		if st != jsonschema.Null {
			return st, true
		}
	}
	return "", false
}

// parseTagInt extracts a named value from a validate tag string (e.g. "required,min=5,max=10")
// and parses it as int64. Used for count-based constraints (MinLength, MinItems, MaxLength, MaxItems).
func parseTagInt(v string, propertyName string) (int64, error) {
	parts := strings.Split(v, propertyName+"=")
	if len(parts) <= 1 {
		return 0, fmt.Errorf("property %s not found", propertyName)
	}

	valStr := parts[1]
	if commaIdx := strings.Index(valStr, ","); commaIdx != -1 {
		valStr = valStr[:commaIdx]
	}

	value, err := strconv.ParseInt(valStr, 10, 64)
	if err != nil {
		return 0, err
	}

	return value, nil
}

// parseTagFloat extracts a named value from a validate tag string (e.g. "required,min=1.5,max=9.9")
// and parses it as float64. Used for value-based constraints (Minimum, Maximum) — JSON Schema defines
// these fields as number even for integer types.
func parseTagFloat(v string, propertyName string) (float64, error) {
	parts := strings.Split(v, propertyName+"=")
	if len(parts) <= 1 {
		return 0.0, fmt.Errorf("property %s not found", propertyName)
	}

	valStr := parts[1]
	if commaIdx := strings.Index(valStr, ","); commaIdx != -1 {
		valStr = valStr[:commaIdx]
	}

	value, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		return 0.0, err
	}

	return value, nil
}

// rejectUnknownFields returns a reflect option that sets additionalProperties: false on the struct
// schemas reachable from the request bodies of routeInfos.
//
// The struct types are collected up front because a type used both as a request and a response body
// shares one component schema, and the first operation to reflect it decides its content. Deciding by
// type keeps the document independent of route order; such a shared schema is closed in responses too,
// which is accurate, since encoding a struct never emits members it does not declare.
func rejectUnknownFields(routeInfos []openapiModels.RouteInfo) func(*jsonschema.ReflectContext) {
	strict := map[reflect.Type]bool{}
	collect := jsonschema.InterceptSchema(func(params jsonschema.InterceptSchemaParams) (bool, error) {
		if t, ok := closableStruct(params); ok {
			strict[t] = true
		}
		return false, nil
	})

	var r jsonschema.Reflector
	for _, routeInfo := range routeInfos {
		if routeInfo.ReqBody != nil {
			// ponytail: a schema the collect pass cannot reflect also fails in the real pass, which reports it.
			_, _ = r.Reflect(routeInfo.ReqBody, collect)
		}
	}

	return jsonschema.InterceptSchema(func(params jsonschema.InterceptSchemaParams) (bool, error) {
		if t, ok := closableStruct(params); ok && strict[t] && params.Schema.AdditionalProperties == nil {
			params.Schema.WithAdditionalProperties(jsonschema.SchemaOrBool{TypeBoolean: new(false)})
		}
		return false, nil
	})
}

// closableStruct reports the struct type of an object schema whose members the JSON decoder checks,
// that is a struct without its own JSON unmarshaler.
func closableStruct(params jsonschema.InterceptSchemaParams) (reflect.Type, bool) {
	if !params.Processed || !params.Value.IsValid() || !params.Schema.HasType(jsonschema.Object) {
		return nil, false
	}

	t := params.Value.Type()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct ||
		reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) ||
		reflect.PointerTo(t).Implements(reflect.TypeFor[json.UnmarshalerFrom]()) {
		return nil, false
	}

	return t, true
}
