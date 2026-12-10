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
