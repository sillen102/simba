package simba_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaErrors"
	"github.com/sillen102/simba/simbaTest/assert"
)

type InnerEmbedded struct {
	Size int `query:"size" default:"10"`
}

type OuterEmbedded struct {
	InnerEmbedded
	Page int `query:"page" default:"1"`
}

type unexportedEmbedded struct {
	Region string `header:"X-Region"`
}

func TestParamsEmbeddedStructsAreFlattened(t *testing.T) {
	t.Parallel()

	type Params struct {
		OuterEmbedded
		unexportedEmbedded
		ID uuid.UUID `path:"id"`
	}

	id := uuid.New()
	r := httptest.NewRequest(http.MethodGet, "/?size=25", nil)
	r.SetPathValue("id", id.String())
	r.Header.Set("X-Region", "eu")

	params, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, 25, params.Size)
	assert.Equal(t, 1, params.Page)
	assert.Equal(t, "eu", params.Region)
	assert.Equal(t, id, params.ID)
}

func TestParamsPointerFields(t *testing.T) {
	t.Parallel()

	type Params struct {
		Name    *string    `query:"name"`
		Count   *int       `query:"count" default:"5"`
		ID      *uuid.UUID `header:"X-ID"`
		Missing *bool      `query:"missing"`
	}

	id := uuid.New()
	r := httptest.NewRequest(http.MethodGet, "/?name=simba", nil)
	r.Header.Set("X-ID", id.String())

	params, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, "simba", *params.Name)
	assert.Equal(t, 5, *params.Count)
	assert.Equal(t, id, *params.ID)
	assert.Nil(t, params.Missing)
}

func TestParamsSliceFields(t *testing.T) {
	t.Parallel()

	type Params struct {
		Tags  []string `query:"tags"`
		IDs   []int    `query:"ids"`
		Flags []*bool  `query:"flags"`
		None  []string `query:"none"`
	}

	r := httptest.NewRequest(http.MethodGet, "/?tags=a,b&tags=c&ids=1,,3&flags=true", nil)

	params, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c"}, params.Tags)
	assert.Equal(t, []int{1, 0, 3}, params.IDs)
	assert.Equal(t, 1, len(params.Flags))
	assert.True(t, *params.Flags[0])
	assert.Nil(t, params.None)

	r = httptest.NewRequest(http.MethodGet, "/?ids=1,x", nil)
	_, err = simba.ParseAndValidateParams[Params](r)
	assert.Error(t, err)
}

func TestParamsDefaults(t *testing.T) {
	t.Parallel()

	type Params struct {
		Sort    string   `query:"sort" default:"asc"`
		Roles   []string `query:"roles" default:"user,viewer"`
		Limit   *int     `query:"limit" default:"20"`
		Session string   `cookie:"session" default:"anon"`
		NoTag   int      `default:"7"`
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	first, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, "asc", first.Sort)
	assert.Equal(t, []string{"user", "viewer"}, first.Roles)
	assert.Equal(t, 20, *first.Limit)
	assert.Equal(t, "anon", first.Session)
	assert.Equal(t, 7, first.NoTag)

	// Defaults must not be shared between requests.
	first.Roles[0] = "changed"
	*first.Limit = 99
	second, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, []string{"user", "viewer"}, second.Roles)
	assert.Equal(t, 20, *second.Limit)

	// A provided value wins over the default.
	r = httptest.NewRequest(http.MethodGet, "/?sort=desc&roles=admin", nil)
	provided, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, "desc", provided.Sort)
	assert.Equal(t, []string{"admin"}, provided.Roles)
}

func TestHandlePanicsOnInvalidTags(t *testing.T) {
	t.Parallel()

	type BadDefaultParams struct {
		Page int `query:"page" default:"abc"`
	}
	type UnsupportedParams struct {
		Page int32 `query:"page"`
	}
	type BadBody struct {
		Age int `json:"age" default:"old"`
	}
	type BadTextBody struct {
		ID CustomID `json:"id" default:"bad"`
	}

	tests := []struct {
		name    string
		create  func()
		message string
	}{
		{
			name: "invalid param default",
			create: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[simba.NoBody, BadDefaultParams]) (*simba.Response[simba.NoBody], error) {
					return nil, nil
				})
			},
			message: `invalid default "abc" on simba_test.BadDefaultParams.Page`,
		},
		{
			name: "unsupported param type",
			create: func() {
				simba.HandleWithAuth(func(ctx context.Context, req *simba.Request[simba.NoBody, UnsupportedParams], _ struct{}) (*simba.Response[simba.NoBody], error) {
					return nil, nil
				}, nil)
			},
			message: "simba_test.UnsupportedParams.Page: unsupported field type int32",
		},
		{
			name: "invalid body default",
			create: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[BadBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
					return nil, nil
				})
			},
			message: `invalid default "old" on simba_test.BadBody.Age`,
		},
		{
			name: "invalid text unmarshaler body default names the json field",
			create: func() {
				simba.Handle(func(ctx context.Context, req *simba.Request[BadTextBody, simba.NoParams]) (*simba.Response[simba.NoBody], error) {
					return nil, nil
				})
			},
			message: `invalid default "bad" on simba_test.BadTextBody.ID: invalid value bad for id`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				r := recover()
				assert.NotNil(t, r)
				assert.True(t, strings.Contains(fmt.Sprint(r), tt.message), fmt.Sprint(r))
			}()
			tt.create()
		})
	}
}

func TestParamsCookieErrorUsesCookieName(t *testing.T) {
	t.Parallel()

	type Params struct {
		SessionID int `cookie:"session_id"`
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: "session_id", Value: "abc"})

	_, err := simba.ParseAndValidateParams[Params](r)
	var simbaErr *simbaErrors.SimbaError
	assert.True(t, errors.As(err, &simbaErr))
	details := simbaErr.Details().([]simbaErrors.ValidationError)
	assert.Equal(t, 1, len(details))
	assert.Equal(t, "session_id", details[0].Field)
}

func TestParamsRepeatedQueryWithLaterCommas(t *testing.T) {
	t.Parallel()

	type Params struct {
		Tags []string `query:"tags"`
	}

	r := httptest.NewRequest(http.MethodGet, "/?tags=a&tags=b,c", nil)
	params, err := simba.ParseAndValidateParams[Params](r)
	assert.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c"}, params.Tags)
}
