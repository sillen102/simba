package simba

import (
	"encoding"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sillen102/simba/simbaErrors"
)

// ParseAndValidateParams creates a new instance of the parameter struct,
// populates it from the request's headers, cookies, path and query, and validates it.
func ParseAndValidateParams[Params any](r *http.Request) (Params, error) {
	var instance Params
	// If instance is NoParams or empty struct, return early
	if _, ok := any(instance).(NoParams); ok {
		return instance, nil
	}
	t := reflect.TypeFor[Params]()
	if t.NumField() == 0 {
		return instance, nil
	}

	validationErrors := paramPlanFor(t).bind(r, reflect.ValueOf(&instance).Elem())

	if len(validationErrors) == 0 {
		if valErrs := ValidateStruct(instance); len(valErrs) > 0 {
			validationErrors = append(validationErrors, valErrs...)
		}
	}

	if len(validationErrors) > 0 {
		return instance, simbaErrors.NewSimbaError(
			http.StatusBadRequest,
			"request validation failed",
			nil,
		).WithReason(simbaErrors.ReasonValidation).WithDetails(validationErrors)
	}

	return instance, nil
}

// prepareBinding builds the parameter plan for Params and the default plan for Body, registers their
// Optional types with the validator and checks the JSON tags of Optional fields in Body and ResponseBody,
// so that invalid tags panic when the handler is created instead of on the first request.
func prepareBinding[Body, Params, ResponseBody any]() {
	if t := reflect.TypeFor[Params](); t.Kind() == reflect.Struct {
		paramPlanFor(t)
		registerValidationTypes(t)
	}
	t := reflect.TypeFor[Body]()
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		bodyDefaultsFor(t)
		registerValidationTypes(t)
	}
	checkOptionalJSONTags(reflect.TypeFor[Body](), map[reflect.Type]bool{})
	checkOptionalJSONTags(reflect.TypeFor[ResponseBody](), map[reflect.Type]bool{})
}

// checkOptionalJSONTags panics on an Optional field reachable from t with the omitempty JSON option:
// encoding/json ignores it on a struct, and encoding/json/v2 also drops null and empty values, so
// clients could no longer tell them from an omitted field. omitzero leaves out only an omitted one.
func checkOptionalJSONTags(t reflect.Type, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true

	if o, ok := reflect.Zero(t).Interface().(optionalValue); ok {
		checkOptionalJSONTags(o.innerType(), seen)
		return
	}
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() && !field.Anonymous {
			continue
		}
		ft := field.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if _, options, _ := strings.Cut(field.Tag.Get("json"), ","); ft.Implements(optionalValueType) &&
			slices.Contains(strings.Split(options, ","), "omitempty") {
			panic(fmt.Sprintf("simba: %s.%s: omitempty is not supported on Optional, use omitzero to leave out an omitted field", t, field.Name))
		}
		checkOptionalJSONTags(field.Type, seen)
	}
}

type paramSource uint8

const (
	sourceNone paramSource = iota // only a default tag
	sourceHeader
	sourceCookie
	sourcePath
	sourceQuery
)

// convertFunc parses s into v, an addressable value of the type the func was built for.
// The error's text is the validation error message.
type convertFunc func(v reflect.Value, s string) error

// paramField is one settable field of a Params struct, with everything needed to bind it.
type paramField struct {
	index   []int // for FieldByIndex, through embedded structs
	source  paramSource
	name    string // header, cookie, path or query name
	errName string // field name in validation errors
	kind    reflect.Kind
	isSlice bool
	convert convertFunc   // for the element when isSlice
	def     reflect.Value // parsed default; invalid when there is no default tag
}

type paramPlan struct {
	fields   []paramField
	hasQuery bool
}

var (
	paramPlans       sync.Map // reflect.Type -> *paramPlan
	bodyDefaultPlans sync.Map // reflect.Type -> []bodyDefault

	timeType            = reflect.TypeFor[time.Time]()
	uuidType            = reflect.TypeFor[uuid.UUID]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// paramPlanFor returns the cached plan for the struct type t, building it on first use.
// It panics if a field has an unsupported type or an invalid default.
func paramPlanFor(t reflect.Type) *paramPlan {
	if p, ok := paramPlans.Load(t); ok {
		return p.(*paramPlan)
	}
	p, _ := paramPlans.LoadOrStore(t, buildParamPlan(t))
	return p.(*paramPlan)
}

func buildParamPlan(t reflect.Type) *paramPlan {
	p := &paramPlan{}
	p.addFields(t, reflect.New(t).Elem(), t, nil)
	return p
}

// addFields adds the fields of st (root, or a struct embedded in it at parent), flattening embedded structs.
func (p *paramPlan) addFields(root reflect.Type, rootValue reflect.Value, st reflect.Type, parent []int) {
	for i := range st.NumField() {
		field := st.Field(i)
		index := append(append(make([]int, 0, len(parent)+1), parent...), i)

		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			p.addFields(root, rootValue, field.Type, index)
			continue
		}
		if !rootValue.FieldByIndex(index).CanSet() {
			continue
		}

		source, name := paramSourceOf(field.Tag)
		defaultTag := field.Tag.Get("default")
		if source == sourceNone && defaultTag == "" {
			continue
		}

		if field.Type.Implements(optionalValueType) {
			panic(fmt.Sprintf("simba: parameter %s.%s: Optional is only supported in JSON bodies, use a pointer for a parameter that may be absent", root, field.Name))
		}

		pf := paramField{
			index:   index,
			source:  source,
			name:    name,
			errName: getFieldName(field),
			kind:    field.Type.Kind(),
			isSlice: field.Type.Kind() == reflect.Slice,
		}
		elemType := field.Type
		if pf.isSlice {
			elemType = elemType.Elem()
		}
		pf.convert = newConverter(elemType, field.Tag.Get("format"), pf.errName)
		if source != sourceNone && pf.convert == nil {
			panic(fmt.Sprintf("simba: parameter %s.%s: unsupported field type %s", root, field.Name, field.Type))
		}
		if defaultTag != "" {
			pf.def = mustParseDefault(root, field, defaultTag)
		}
		if source == sourceQuery {
			p.hasQuery = true
		}
		p.fields = append(p.fields, pf)
	}
}

// paramSourceOf picks the source of a field: header > cookie > path > query.
func paramSourceOf(tag reflect.StructTag) (paramSource, string) {
	if name := tag.Get("header"); name != "" {
		return sourceHeader, name
	}
	if name := tag.Get("cookie"); name != "" {
		return sourceCookie, name
	}
	if name := tag.Get("path"); name != "" {
		return sourcePath, name
	}
	if name := tag.Get("query"); name != "" {
		return sourceQuery, name
	}
	return sourceNone, ""
}

// getFieldName returns the parameter name from struct tags.
func getFieldName(field reflect.StructField) string {
	if header := field.Tag.Get("header"); header != "" {
		return header
	} else if path := field.Tag.Get("path"); path != "" {
		return path
	} else if query := field.Tag.Get("query"); query != "" {
		return query
	} else if cookie := field.Tag.Get("cookie"); cookie != "" {
		return cookie
	} else if json := field.Tag.Get("json"); json != "" {
		return json
	}
	return field.Name
}

// bind sets the fields of v (a Params struct) from r and returns the binding errors.
func (p *paramPlan) bind(r *http.Request, v reflect.Value) []simbaErrors.ValidationError {
	var query url.Values
	if p.hasQuery {
		query = r.URL.Query()
	}

	var errs []simbaErrors.ValidationError
	for i := range p.fields {
		f := &p.fields[i]
		fieldValue := v.FieldByIndex(f.index)

		var err *simbaErrors.ValidationError
		switch f.source {
		case sourceHeader:
			err = f.setOne(fieldValue, r.Header.Get(f.name))
		case sourceCookie:
			cookie, cookieErr := r.Cookie(f.name)
			if cookieErr != nil {
				f.setDefault(fieldValue)
				continue
			}
			err = f.setOne(fieldValue, cookie.Value)
		case sourcePath:
			err = f.setOne(fieldValue, r.PathValue(f.name))
		case sourceQuery:
			values := query[f.name]
			if len(values) == 0 {
				f.setDefault(fieldValue)
				continue
			}
			err = f.set(fieldValue, splitCommas(values))
		default:
			f.setDefault(fieldValue)
		}
		if err != nil {
			errs = append(errs, *err)
		}
	}
	return errs
}

// splitCommas splits comma-separated query values.
func splitCommas(values []string) []string {
	if len(values) == 1 && !strings.Contains(values[0], ",") {
		return values
	}
	var result []string
	for _, value := range values {
		result = append(result, strings.Split(value, ",")...)
	}
	return result
}

func (f *paramField) setDefault(fieldValue reflect.Value) {
	if f.def.IsValid() {
		fieldValue.Set(cloneValue(f.def))
	}
}

// setOne sets a single value. An empty value leaves a non-slice field unset.
func (f *paramField) setOne(fieldValue reflect.Value, value string) *simbaErrors.ValidationError {
	if f.isSlice {
		return f.set(fieldValue, []string{value})
	}
	if value == "" {
		return nil
	}
	if err := f.convert(fieldValue, value); err != nil {
		return &simbaErrors.ValidationError{Field: f.errName, Err: err.Error()}
	}
	return nil
}

// set sets one or more values. Empty values are left as the zero value.
func (f *paramField) set(fieldValue reflect.Value, values []string) *simbaErrors.ValidationError {
	if !f.isSlice {
		if len(values) == 1 {
			return f.setOne(fieldValue, values[0])
		}
		return &simbaErrors.ValidationError{
			Field: f.errName,
			Err:   fmt.Sprintf("unsupported field type: %v", f.kind),
		}
	}

	slice := reflect.MakeSlice(fieldValue.Type(), len(values), len(values))
	for i, value := range values {
		if value == "" {
			continue
		}
		if err := f.convert(slice.Index(i), value); err != nil {
			return &simbaErrors.ValidationError{Field: f.errName, Err: err.Error()}
		}
	}
	fieldValue.Set(slice)
	return nil
}

// newConverter returns the converter for a single value of type t, or nil if t is not supported.
// format is the time layout from the format tag; fieldName is used in TextUnmarshaler errors.
func newConverter(t reflect.Type, format, fieldName string) convertFunc {
	switch {
	case t.Kind() == reflect.Pointer:
		elemType := t.Elem()
		elem := newConverter(elemType, format, fieldName)
		if elem == nil {
			return nil
		}
		return func(v reflect.Value, s string) error {
			if v.IsNil() {
				v.Set(reflect.New(elemType))
			}
			return elem(v.Elem(), s)
		}
	case t == timeType:
		if format == "" {
			format = time.RFC3339
		}
		return func(v reflect.Value, s string) error {
			timeVal, err := time.Parse(format, s)
			if err != nil {
				return fmt.Errorf("invalid time parameter value: %s", s)
			}
			*v.Addr().Interface().(*time.Time) = timeVal
			return nil
		}
	case t == uuidType:
		return func(v reflect.Value, s string) error {
			uuidVal, err := uuid.Parse(s)
			if err != nil {
				return fmt.Errorf("invalid UUID parameter value: %s", s)
			}
			*v.Addr().Interface().(*uuid.UUID) = uuidVal
			return nil
		}
	case reflect.PointerTo(t).Implements(textUnmarshalerType):
		return func(v reflect.Value, s string) error {
			if err := v.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(s)); err != nil {
				return fmt.Errorf("invalid value %s for %s", s, fieldName)
			}
			return nil
		}
	}

	switch t.Kind() {
	case reflect.String:
		return func(v reflect.Value, s string) error {
			v.SetString(s)
			return nil
		}
	case reflect.Int, reflect.Int64:
		return func(v reflect.Value, s string) error {
			intVal, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return fmt.Errorf("invalid int parameter value: %s", s)
			}
			v.SetInt(intVal)
			return nil
		}
	case reflect.Bool:
		return func(v reflect.Value, s string) error {
			boolVal, err := strconv.ParseBool(s)
			if err != nil {
				return fmt.Errorf("invalid bool parameter value: %s", s)
			}
			v.SetBool(boolVal)
			return nil
		}
	case reflect.Float64:
		return func(v reflect.Value, s string) error {
			floatVal, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return fmt.Errorf("invalid float parameter value: %s", s)
			}
			v.SetFloat(floatVal)
			return nil
		}
	default:
		return nil
	}
}

// mustParseDefault parses the default tag of field (of struct type owner), panicking if it is invalid.
func mustParseDefault(owner reflect.Type, field reflect.StructField, defaultTag string) reflect.Value {
	v, err := parseDefault(field.Type, defaultTag, field.Tag.Get("format"), getFieldName(field))
	if err != nil {
		panic(fmt.Sprintf("simba: invalid default %q on %s.%s: %s", defaultTag, owner, field.Name, err.Err))
	}
	return v
}

// parseDefault parses a default tag into a value of type t. A pointer gets a new value, an Optional a set
// value; comma-separated values fill a slice.
func parseDefault(t reflect.Type, defaultTag, format, fieldName string) (reflect.Value, *simbaErrors.ValidationError) {
	v := reflect.New(t).Elem()
	if o, ok := v.Interface().(optionalValue); ok {
		inner, err := parseDefault(o.innerType(), defaultTag, format, fieldName)
		if err != nil {
			return v, err
		}
		v.Set(reflect.ValueOf(o.someOf(inner.Interface())))
		return v, nil
	}
	if t.Kind() == reflect.Pointer {
		elem, err := parseDefault(t.Elem(), defaultTag, format, fieldName)
		if err != nil {
			return v, err
		}
		v.Set(elem.Addr())
		return v, nil
	}

	f := paramField{errName: fieldName, kind: t.Kind(), isSlice: t.Kind() == reflect.Slice}
	elemType := t
	if f.isSlice {
		elemType = t.Elem()
	}
	if f.convert = newConverter(elemType, format, fieldName); f.convert == nil {
		return v, &simbaErrors.ValidationError{Field: fieldName, Err: fmt.Sprintf("unsupported field type: %v", t)}
	}
	return v, f.set(v, strings.Split(defaultTag, ","))
}

// cloneValue copies pointers, slices and the value of an Optional so that requests never share a default.
// ponytail: shallow below that level (e.g. a TextUnmarshaler struct holding a map); deep-copy if one shows up.
func cloneValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		c := reflect.New(v.Type().Elem())
		c.Elem().Set(cloneValue(v.Elem()))
		return c
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := range v.Len() {
			c.Index(i).Set(cloneValue(v.Index(i)))
		}
		return c
	case reflect.Struct:
		// A default Optional is always set, so its validation value is the value.
		if o, ok := v.Interface().(optionalValue); ok {
			if inner := reflect.ValueOf(o.validationValue()); inner.IsValid() && inner.Type() == o.innerType() {
				return reflect.ValueOf(o.someOf(cloneValue(inner).Interface()))
			}
		}
		return v
	default:
		return v
	}
}

// bodyDefault is a request body field with a default tag.
type bodyDefault struct {
	index int
	value reflect.Value
}

// bodyDefaultsFor returns the cached defaults of the struct type t, parsing them on first use.
// It panics if a default is invalid.
func bodyDefaultsFor(t reflect.Type) []bodyDefault {
	if d, ok := bodyDefaultPlans.Load(t); ok {
		return d.([]bodyDefault)
	}
	var defaults []bodyDefault
	v := reflect.New(t).Elem()
	for i := range t.NumField() {
		field := t.Field(i)
		defaultTag := field.Tag.Get("default")
		if defaultTag == "" || !v.Field(i).CanSet() {
			continue
		}
		defaults = append(defaults, bodyDefault{index: i, value: mustParseDefault(t, field, defaultTag)})
	}
	d, _ := bodyDefaultPlans.LoadOrStore(t, defaults)
	return d.([]bodyDefault)
}
