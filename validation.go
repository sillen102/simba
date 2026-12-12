package simba

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
	en_translations "github.com/go-playground/validator/v10/translations/en"

	"github.com/sillen102/simba/simbaErrors"
)

var (
	trans    ut.Translator
	validate *validator.Validate

	// validateMu guards registrations on validate, which the validator does not synchronise,
	// against validations running at the same time.
	validateMu sync.RWMutex
	// validationRoots holds the types ValidateStruct has registered, for a lock-free fast path.
	validationRoots sync.Map
	// validationTypes holds the struct types already walked, under validateMu.
	validationTypes = map[reflect.Type]bool{}

	optionalValueType = reflect.TypeFor[optionalValue]()
	nullMarkerPtrType = reflect.TypeFor[*nullMarker]()
)

func init() {
	enLocale := en.New()
	trans, _ = ut.New(enLocale, enLocale).GetTranslator("en")

	validate = validator.New(validator.WithRequiredStructEnabled())
	validate.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "" || name == "-" {
			return fld.Name
		}
		return name
	})
	if err := en_translations.RegisterDefaultTranslations(validate, trans); err != nil {
		panic(fmt.Errorf("failed to register default translations for validator: %w", err))
	}

	// notnull fails only for an explicit null Optional, which the validator sees as a nil *nullMarker.
	_ = validate.RegisterValidation("notnull", func(fl validator.FieldLevel) bool {
		return fl.Field().Type() != nullMarkerPtrType
	}, true)
	_ = validate.RegisterTranslation("notnull", trans,
		func(ut ut.Translator) error { return ut.Add("notnull", "{0} must not be null", true) },
		func(ut ut.Translator, fe validator.FieldError) string {
			t, _ := ut.T("notnull", fe.Field())
			return t
		})
}

// Validator returns the validator instance for the application, to register custom validations on.
// Register before serving requests: the validator is not safe for registration during validation.
func Validator() *validator.Validate {
	return validate
}

// ValidateStruct validates request with the validate tags of its fields. It returns nil if
// request is nil or valid, and one error per invalid field otherwise. The field of an error is
// its path from the root, using JSON names: address.zip or roles[1].
func ValidateStruct(request any) []simbaErrors.ValidationError {
	if request == nil {
		return nil
	}
	registerValidationTypes(reflect.TypeOf(request))

	validateMu.RLock()
	err := validate.Struct(request)
	validateMu.RUnlock()
	if err == nil {
		return nil
	}

	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) {
		return []simbaErrors.ValidationError{{Field: "unknown", Err: "validation failed"}}
	}

	out := make([]simbaErrors.ValidationError, len(validationErrors))
	for i, e := range validationErrors {
		field := e.Namespace()
		if _, rest, ok := strings.Cut(field, "."); ok {
			field = rest
		}
		out[i] = simbaErrors.ValidationError{Field: field, Err: e.Translate(trans)}
	}
	return out
}

// registerValidationTypes teaches the validator the Optional types reachable from t: their values
// are validated instead of the wrapper, and their validate tags are rewritten, see [optionalRule].
// It panics on a tag Optional does not support.
func registerValidationTypes(t reflect.Type) {
	if _, ok := validationRoots.Load(t); ok {
		return
	}
	validateMu.Lock()
	defer validateMu.Unlock()
	walkValidationType(t)
	validationRoots.Store(t, true)
}

func walkValidationType(t reflect.Type) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || validationTypes[t] {
		return
	}
	validationTypes[t] = true

	zero := reflect.Zero(t).Interface()
	if o, ok := zero.(optionalValue); ok {
		validate.RegisterCustomTypeFunc(func(v reflect.Value) any {
			return v.Interface().(optionalValue).validationValue()
		}, zero)
		walkValidationType(o.innerType())
		return
	}

	rules := map[string]string{}
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() && !field.Anonymous {
			continue
		}
		walkValidationType(field.Type)
		if tag, ok := field.Tag.Lookup("validate"); ok {
			if rule, changed := optionalRule(t, field, tag); changed {
				rules[field.Name] = rule
			}
		}
	}
	if len(rules) > 0 {
		validate.RegisterStructValidationMapRules(rules, zero)
	}
}

// optionalRule rewrites the validate tag of field for each level (the field, then one per dive)
// whose type is an Optional: the presence tags (notnull, required_*, excluded_*) stay first, then
// omitnil, so that the remaining tags skip an omitted or null Optional. It panics on a plain required.
func optionalRule(owner reflect.Type, field reflect.StructField, tag string) (string, bool) {
	t := field.Type
	isOptional := func() bool {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		return t.Implements(optionalValueType)
	}

	var out, presence, rest []string
	changed := false
	inKeys := false
	flush := func(optional bool) {
		if optional {
			out = append(append(append(out, presence...), "omitnil"), rest...)
			changed = true
		} else {
			out = append(append(out, presence...), rest...)
		}
		presence, rest = nil, nil
	}

	optional := isOptional()
	for _, part := range strings.Split(tag, ",") {
		name, _, _ := strings.Cut(part, "=")
		switch {
		case inKeys:
			out = append(out, part)
			inKeys = name != "endkeys"
		case name == "keys":
			flush(optional && len(presence)+len(rest) > 0)
			out = append(out, part)
			inKeys = true
		case name == "dive":
			// An Optional of a collection needs omitnil before diving into its value.
			flush(optional)
			out = append(out, part)
			if optional {
				t = reflect.Zero(t).Interface().(optionalValue).innerType()
			}
			if k := t.Kind(); k == reflect.Slice || k == reflect.Array || k == reflect.Map {
				t = t.Elem()
			}
			optional = isOptional()
		case optional && name == "required":
			panic(fmt.Sprintf("simba: %s.%s: required is not supported on Optional, use the value type for a field that must be set", owner, field.Name))
		case optional && (name == "notnull" || strings.HasPrefix(name, "required_") || strings.HasPrefix(name, "excluded_")):
			presence = append(presence, part)
		case optional && name == "omitnil":
			// flush puts omitnil before the tags of this level
		default:
			rest = append(rest, part)
		}
	}
	flush(optional && len(presence)+len(rest) > 0)
	return strings.Join(out, ","), changed
}
