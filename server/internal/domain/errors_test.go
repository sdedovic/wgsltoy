package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestError_WithInternal(t *testing.T) {
	err := ErrNotFound.WithInternal("shader %s", "abc")

	assert.ErrorIs(t, fmt.Errorf("wrapped: %w", err), ErrNotFound, "still matches its sentinel")
	assert.NotErrorIs(t, err, ErrUnauthorized)
	assert.Equal(t, "The requested resource was not found.: shader abc", err.Error(), "logs see the detail")
	assert.Empty(t, ErrNotFound.Internal, "the sentinel is unchanged")

	body, jsonErr := json.Marshal(err)
	assert.NoError(t, jsonErr)
	assert.JSONEq(t, `{"errorClass":"NOT_FOUND","causedBy":"The requested resource was not found."}`, string(body))
}

func TestValidationError_JSON(t *testing.T) {
	body, err := json.Marshal(NewValidationError("email", "is not valid"))
	assert.NoError(t, err)
	assert.JSONEq(t, `{"errorClass":"VALIDATION_FAILURE","causedBy":"Field 'email' is not valid.","field":"email","fieldMessage":"is not valid"}`, string(body))

	body, err = json.Marshal(NewValidationError("", "Supplied shader id is not valid"))
	assert.NoError(t, err)
	assert.JSONEq(t, `{"errorClass":"VALIDATION_FAILURE","causedBy":"Supplied shader id is not valid."}`, string(body))
}

func TestValidationError_IsSentinel(t *testing.T) {
	assert.True(t, errors.Is(fmt.Errorf("register: %w", ErrUsernameBanned), ErrUsernameBanned))
}
