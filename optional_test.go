package simba_test

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest/assert"
)

type optAddress struct {
	Zip string `json:"zip" validate:"len=5"`
}

type optPatch struct {
	Name    simba.Optional[string]            `json:"name" validate:"min=3"`
	Email   simba.Optional[string]            `json:"email" validate:"notnull,email"`
	Status  simba.Optional[string]            `json:"status" validate:"oneof=open cancelled"`
	Reason  simba.Optional[string]            `json:"reason" validate:"required_if=Status cancelled"`
	Address simba.Optional[optAddress]        `json:"address"`
	Tags    []simba.Optional[string]          `json:"tags" validate:"dive,email"`
	Roles   simba.Optional[[]string]          `json:"roles" validate:"max=2,dive,oneof=admin user"`
	Limits  map[string]simba.Optional[int]    `json:"limits" validate:"dive,max=10"`
	Owner   simba.Optional[*optAddress]       `json:"owner"`
	Meta    map[string]simba.Optional[string] `json:"meta"`
	Note    simba.Optional[string]            `json:"note" validate:"excluded_if=Status open"`
	Code    simba.Optional[string]            `json:"code" validate:"omitempty,min=3"`
}

func TestOptionalStates(t *testing.T) {
	t.Parallel()

	omitted := simba.Optional[int]{}
	assert.False(t, omitted.IsSet())
	assert.False(t, omitted.IsNull())
	assert.True(t, omitted.IsZero())
	assert.Equal(t, 7, omitted.ValueOr(7))

	null := simba.Null[int]()
	assert.True(t, null.IsSet())
	assert.True(t, null.IsNull())
	assert.False(t, null.IsZero())
	_, ok := null.Get()
	assert.False(t, ok)
	assert.Equal(t, 7, null.ValueOr(7))

	some := simba.Some(3)
	assert.True(t, some.IsSet())
	assert.False(t, some.IsNull())
	v, ok := some.Get()
	assert.True(t, ok)
	assert.Equal(t, 3, v)
	assert.Equal(t, 3, some.ValueOr(7))
}

func TestOptionalDecode(t *testing.T) {
	t.Parallel()

	var p optPatch
	err := json.Unmarshal([]byte(`{"name":"bob","email":null,"address":{"zip":"12345"},"tags":[null,"a@b.c"],"owner":null}`), &p)
	assert.NoError(t, err)

	assert.Equal(t, simba.Some("bob"), p.Name)
	assert.Equal(t, simba.Null[string](), p.Email)
	assert.Equal(t, simba.Optional[string]{}, p.Status)
	assert.Equal(t, simba.Some(optAddress{Zip: "12345"}), p.Address)
	assert.Equal(t, []simba.Optional[string]{simba.Null[string](), simba.Some("a@b.c")}, p.Tags)
	assert.True(t, p.Owner.IsNull())

	t.Run("unknown member inside an optional struct is rejected", func(t *testing.T) {
		var p optPatch
		err := json.Unmarshal([]byte(`{"address":{"zip":"12345","x":1}}`), &p, json.RejectUnknownMembers(true))
		assert.Error(t, err)
	})
}

func TestOptionalEncode(t *testing.T) {
	t.Parallel()

	type resp struct {
		A simba.Optional[string] `json:"a,omitzero"`
		B simba.Optional[string] `json:"b,omitzero"`
		C simba.Optional[string] `json:"c,omitzero"`
		D simba.Optional[string] `json:"d"`
	}
	in := resp{B: simba.Null[string](), C: simba.Some("x")}
	want := `{"b":null,"c":"x","d":null}`

	b, err := json.Marshal(in)
	assert.NoError(t, err)
	assert.Equal(t, want, string(b))

	// encoding/json, for callers that still encode with v1.
	b, err = jsonv1.Marshal(in)
	assert.NoError(t, err)
	assert.Equal(t, want, string(b))
}

func TestOptionalValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		patch optPatch
		want  []string // fields with errors
	}{
		{name: "all omitted", patch: optPatch{}},
		{
			name:  "all null",
			patch: optPatch{Name: simba.Null[string](), Status: simba.Null[string](), Reason: simba.Null[string](), Address: simba.Null[optAddress](), Roles: simba.Null[[]string]()},
		},
		{name: "empty value is validated", patch: optPatch{Name: simba.Some("")}, want: []string{"name"}},
		{name: "valid value", patch: optPatch{Name: simba.Some("bob"), Email: simba.Some("a@b.c")}},
		{name: "notnull rejects null", patch: optPatch{Email: simba.Null[string]()}, want: []string{"email"}},
		{name: "notnull still validates the value", patch: optPatch{Email: simba.Some("nope")}, want: []string{"email"}},
		{name: "required_if omitted", patch: optPatch{Status: simba.Some("cancelled")}, want: []string{"reason"}},
		{name: "required_if null", patch: optPatch{Status: simba.Some("cancelled"), Reason: simba.Null[string]()}, want: []string{"reason"}},
		{name: "required_if met", patch: optPatch{Status: simba.Some("cancelled"), Reason: simba.Some("late")}},
		{name: "required_if not triggered", patch: optPatch{Status: simba.Some("open")}},
		{name: "excluded_if with value", patch: optPatch{Status: simba.Some("open"), Note: simba.Some("x")}, want: []string{"note"}},
		{name: "excluded_if with null", patch: optPatch{Status: simba.Some("open"), Note: simba.Null[string]()}},
		{name: "omitempty skips null", patch: optPatch{Code: simba.Null[string]()}},
		{name: "omitempty allows an empty value", patch: optPatch{Code: simba.Some("")}},
		{name: "omitempty still validates a non-empty value", patch: optPatch{Code: simba.Some("ab")}, want: []string{"code"}},
		{name: "omitempty with a valid value", patch: optPatch{Code: simba.Some("abc")}},
		{name: "nested struct path", patch: optPatch{Address: simba.Some(optAddress{Zip: "1"})}, want: []string{"address.zip"}},
		{name: "slice of optional", patch: optPatch{Tags: []simba.Optional[string]{simba.Null[string](), simba.Some("nope")}}, want: []string{"tags[1]"}},
		{name: "optional of slice", patch: optPatch{Roles: simba.Some([]string{"admin", "root"})}, want: []string{"roles[1]"}},
		{name: "optional of slice too long", patch: optPatch{Roles: simba.Some([]string{"admin", "user", "user"})}, want: []string{"roles"}},
		{name: "map of optional", patch: optPatch{Limits: map[string]simba.Optional[int]{"a": simba.Null[int](), "b": simba.Some(11)}}, want: []string{"limits[b]"}},
		{name: "optional of pointer", patch: optPatch{Owner: simba.Some(&optAddress{Zip: "1"})}, want: []string{"owner.zip"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			errs := simba.ValidateStruct(tt.patch)
			fields := make([]string, len(errs))
			for i, e := range errs {
				fields[i] = e.Field
			}
			assert.Equal(t, len(tt.want), len(fields), "errors: %v", errs)
			for i := range tt.want {
				assert.Equal(t, tt.want[i], fields[i])
			}
		})
	}

	t.Run("notnull message", func(t *testing.T) {
		t.Parallel()

		errs := simba.ValidateStruct(optPatch{Email: simba.Null[string]()})
		assert.Equal(t, "email must not be null", errs[0].Err)
	})
}

func TestOptionalRequiredPanics(t *testing.T) {
	t.Parallel()

	type body struct {
		Name simba.Optional[string] `json:"name" validate:"required,min=3"`
	}
	defer func() {
		r := recover()
		assert.NotNil(t, r)
		assert.Contains(t, "required is not supported on Optional", r.(string))
	}()
	simba.Handle(func(ctx context.Context, req *simba.Request[body, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
		return nil, nil
	})
}

func TestOptionalParamPanics(t *testing.T) {
	t.Parallel()

	type params struct {
		Page simba.Optional[int] `query:"page"`
	}
	defer func() {
		r := recover()
		assert.NotNil(t, r)
		assert.Contains(t, "Optional is only supported in JSON bodies", r.(string))
	}()
	simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, params]) (*simba.Response[simba.NoBody], error) {
		return nil, nil
	})
}

func TestOptionalJSONOmitemptyPanics(t *testing.T) {
	t.Parallel()

	type withOmitempty struct {
		Name simba.Optional[string] `json:"name,omitempty"`
	}
	type nested struct {
		Items []withOmitempty `json:"items"`
	}
	type withOmitzero struct {
		Name simba.Optional[string] `json:"name,omitzero"`
	}

	tests := []struct {
		name     string
		register func()
		panics   bool
	}{
		{
			name: "request body",
			register: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[withOmitempty, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
					return nil, nil
				})
			},
			panics: true,
		},
		{
			name: "response body, nested in a slice",
			register: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, simba.NoParams]) (*simba.Response[nested], error) {
					return nil, nil
				})
			},
			panics: true,
		},
		{
			name: "omitzero is fine",
			register: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[withOmitzero, simba.NoParams]) (*simba.Response[withOmitzero], error) {
					return nil, nil
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			defer func() {
				r := recover()
				if !tt.panics {
					assert.Nil(t, r)
					return
				}
				assert.NotNil(t, r)
				assert.Contains(t, "omitempty is not supported on Optional, use omitzero", r.(string))
			}()
			tt.register()
		})
	}
}

type optDefaults struct {
	Size  simba.Optional[int]      `json:"size" default:"10"`
	Tags  simba.Optional[[]string] `json:"tags" default:"a,b"`
	Name  simba.Optional[string]   `json:"name" validate:"min=3"`
	Email simba.Optional[string]   `json:"email" validate:"notnull,email"`
}

func postOptional(t *testing.T, body string, handle func(optDefaults)) *httptest.ResponseRecorder {
	t.Helper()

	app := simba.New()
	app.Router.PATCH("/x", simba.Handle(func(ctx context.Context, req *simba.Request[optDefaults, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
		handle(req.Body)
		return &simba.Response[simba.NoBody]{Status: http.StatusNoContent}, nil
	}))
	req := httptest.NewRequest(http.MethodPatch, "/x", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.Router.ServeHTTP(w, req)
	return w
}

func TestOptionalHandler(t *testing.T) {
	t.Parallel()

	t.Run("default applies only when omitted", func(t *testing.T) {
		t.Parallel()

		var got []optDefaults
		for _, body := range []string{`{}`, `{"size":null,"tags":null}`, `{"size":3,"tags":["c"]}`} {
			w := postOptional(t, body, func(b optDefaults) { got = append(got, b) })
			assert.Equal(t, http.StatusNoContent, w.Code)
		}

		assert.Equal(t, simba.Some(10), got[0].Size)
		assert.Equal(t, simba.Some([]string{"a", "b"}), got[0].Tags)
		assert.Equal(t, simba.Null[int](), got[1].Size)
		assert.Equal(t, simba.Null[[]string](), got[1].Tags)
		assert.Equal(t, simba.Some(3), got[2].Size)
		assert.Equal(t, simba.Some([]string{"c"}), got[2].Tags)
	})

	t.Run("default slice is not shared between requests", func(t *testing.T) {
		t.Parallel()

		postOptional(t, `{}`, func(b optDefaults) { v, _ := b.Tags.Get(); v[0] = "changed" })
		postOptional(t, `{}`, func(b optDefaults) { assert.Equal(t, simba.Some([]string{"a", "b"}), b.Tags) })
	})

	t.Run("validation errors", func(t *testing.T) {
		t.Parallel()

		w := postOptional(t, `{"name":"ab","email":null}`, func(optDefaults) { t.Error("handler called") })
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		assert.Contains(t, `"field":"name"`, w.Body.String())
		assert.Contains(t, `"field":"email"`, w.Body.String())
	})

	t.Run("type mismatch names the field and the value type", func(t *testing.T) {
		t.Parallel()

		w := postOptional(t, `{"name":5}`, func(optDefaults) { t.Error("handler called") })
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		var problem simbaErrors.ErrorResponse
		assert.NoError(t, jsonv1.Unmarshal(w.Body.Bytes(), &problem))
		assert.Equal(t, []simbaErrors.FieldError{{Field: "name", Detail: "expected string"}}, problem.Errors)
	})
}

type optSchemaBody struct {
	Name    simba.Optional[string]     `json:"name"`
	Address simba.Optional[optAddress] `json:"address"`
}

func TestOptionalOpenAPISchema(t *testing.T) {
	t.Parallel()

	router := simba.Default().Router
	router.PATCH("/opt", simba.Handle(func(_ context.Context, _ *simba.Request[optSchemaBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
		return &simba.Response[simba.NoBody]{}, nil
	}))
	assert.NoError(t, router.GenerateOpenAPIDocumentation(context.Background(), "Test", "1.0.0"))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]jsonv1.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	assert.NoError(t, jsonv1.Unmarshal(w.Body.Bytes(), &doc))
	props := doc.Components.Schemas["SimbaTestOptSchemaBody"].Properties

	assert.Equal(t, `{"type":["string","null"]}`, string(props["name"]))
	assert.Equal(t, `{"oneOf":[{"$ref":"#/components/schemas/SimbaTestOptAddress"},{"type":"null"}]}`, string(props["address"]))
}

func TestOptionalArrayDiveSkipsNull(t *testing.T) {
	t.Parallel()

	type body struct {
		Emails [2]simba.Optional[string] `json:"emails" validate:"dive,email"`
	}

	assert.Equal(t, 0, len(simba.ValidateStruct(body{Emails: [2]simba.Optional[string]{simba.Null[string](), simba.Some("a@b.c")}})))
	assert.Equal(t, 1, len(simba.ValidateStruct(body{Emails: [2]simba.Optional[string]{simba.Null[string](), simba.Some("nope")}})))
}

func TestOptionalMapKeysValidation(t *testing.T) {
	t.Parallel()

	type body struct {
		Limits map[string]simba.Optional[int] `json:"limits" validate:"dive,keys,min=2,endkeys,max=10"`
	}

	tests := []struct {
		name   string
		limits map[string]simba.Optional[int]
		want   []string // fields with errors
	}{
		{name: "valid key and value", limits: map[string]simba.Optional[int]{"ab": simba.Some(5)}},
		{name: "null value is skipped", limits: map[string]simba.Optional[int]{"ab": simba.Null[int]()}},
		{name: "value is validated", limits: map[string]simba.Optional[int]{"ab": simba.Some(11)}, want: []string{"limits[ab]"}},
		{name: "key is validated even with a null value", limits: map[string]simba.Optional[int]{"a": simba.Null[int]()}, want: []string{"limits[a]"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			errs := simba.ValidateStruct(body{Limits: tt.limits})
			fields := make([]string, len(errs))
			for i, e := range errs {
				fields[i] = e.Field
			}
			assert.Equal(t, len(tt.want), len(fields), "errors: %v", errs)
			for i := range tt.want {
				assert.Equal(t, tt.want[i], fields[i])
			}
		})
	}
}
