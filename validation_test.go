package simba_test

import (
	"testing"

	"github.com/sillen102/simba"
	"github.com/sillen102/simba/simbaTest/assert"
)

func TestValidateStruct_NilRequestReturnsNil(t *testing.T) {
	t.Parallel()

	assert.Nil(t, simba.ValidateStruct(nil))
}

func TestValidateStruct_ValidStructReturnsNil(t *testing.T) {
	t.Parallel()

	type validRequest struct {
		Name string `json:"name" validate:"required"`
		Age  int    `json:"age" validate:"gte=0"`
	}

	errors := simba.ValidateStruct(validRequest{
		Name: "Jane",
		Age:  42,
	})

	assert.Nil(t, errors)
}

func TestValidateStruct_UsesJsonTagForFieldName(t *testing.T) {
	t.Parallel()

	type request struct {
		FirstName string `json:"first_name" validate:"required"`
	}

	errors := simba.ValidateStruct(request{})

	assert.NotNil(t, errors)
	assert.Equal(t, 1, len(errors))
	assert.Equal(t, "first_name", errors[0].Field)
	assert.NotEqual(t, "", errors[0].Err)
}

func TestValidateStruct_FallsBackToStructFieldNameWithoutJsonTag(t *testing.T) {
	t.Parallel()

	type request struct {
		FirstName string `validate:"required"`
	}

	errors := simba.ValidateStruct(request{})

	assert.NotNil(t, errors)
	assert.Equal(t, 1, len(errors))
	assert.Equal(t, "FirstName", errors[0].Field)
	assert.NotEqual(t, "", errors[0].Err)
}

func TestValidateStruct_PointerInputUsesJsonTagFieldName(t *testing.T) {
	t.Parallel()

	type request struct {
		Email string `json:"email" validate:"required"`
	}

	req := &request{}
	errors := simba.ValidateStruct(req)

	assert.NotNil(t, errors)
	assert.Equal(t, 1, len(errors))
	assert.Equal(t, "email", errors[0].Field)
	assert.NotEqual(t, "", errors[0].Err)
}

func TestValidateStruct_ReportsPathWithoutRoot(t *testing.T) {
	t.Parallel()

	type address struct {
		Zip string `json:"zip" validate:"len=5"`
	}
	type request struct {
		Address address  `json:"address"`
		Roles   []string `json:"roles" validate:"dive,oneof=admin user"`
	}

	errors := simba.ValidateStruct(&request{Address: address{Zip: "1"}, Roles: []string{"admin", "root"}})

	assert.Equal(t, 2, len(errors))
	assert.Equal(t, "address.zip", errors[0].Field)
	assert.Equal(t, "roles[1]", errors[1].Field)
}

// Not parallel: registering on the validator is not safe while other tests validate.
func TestValidateStruct_KeepsUserMapRules(t *testing.T) {
	type mapRulesRequest struct {
		Name string `json:"name"`
	}
	simba.Validator().RegisterStructValidationMapRules(map[string]string{"Name": "required"}, mapRulesRequest{})

	errs := simba.ValidateStruct(mapRulesRequest{})
	assert.Equal(t, 1, len(errs))
	assert.Equal(t, "name", errs[0].Field)
}

// Not parallel: registering on the validator is not safe while other tests validate.
func TestValidateStruct_OptionalWithDiveAliasBeforeKeys(t *testing.T) {
	simba.Validator().RegisterAlias("simbadive", "dive")
	type aliasRequest struct {
		Counts simba.Optional[map[string]int] `json:"counts" validate:"simbadive,keys,min=2,endkeys"`
	}

	assert.Nil(t, simba.ValidateStruct(aliasRequest{}))
	assert.Nil(t, simba.ValidateStruct(aliasRequest{Counts: simba.Some(map[string]int{"ab": 1})}))
	assert.Equal(t, 1, len(simba.ValidateStruct(aliasRequest{Counts: simba.Some(map[string]int{"a": 1})})))
}

func TestValidateStruct_DiveIntoOptionalWithoutTagsSkipsValue(t *testing.T) {
	t.Parallel()

	type diveRequest struct {
		Values simba.Optional[[]simba.Optional[any]] `json:"values" validate:"dive"`
	}

	assert.Nil(t, simba.ValidateStruct(diveRequest{Values: simba.Some([]simba.Optional[any]{simba.Some[any](nil)})}))
}
