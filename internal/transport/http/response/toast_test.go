package response_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

type testInput struct {
	Name     string `validate:"required,min=2,max=10"`
	Category string `validate:"required,oneof=Tops Bottoms Shoes"`
	Email    string `validate:"omitempty,url"`
}

func TestErrorWithToast(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	response.ErrorWithToast(w, r, http.StatusBadRequest, "something went wrong")

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "none", w.Header().Get("HX-Reswap"), "only the OOB toast may swap")
	body := w.Body.String()
	assert.Contains(t, body, "toast-container")
	assert.Contains(t, body, "something went wrong")
	assert.NotContains(t, body, "gopher/happy.svg", "error toasts stay plain")
}

func TestSuccessWithToast(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	response.SuccessWithToast(w, r, "Item saved")

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "toast-container")
	assert.Contains(t, body, "Item saved")
	assert.Contains(t, body, `src="/static/img/gopher/happy.svg"`)
}

func TestUnitSuccessWithToastAction(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)

	response.SuccessWithToastAction(w, r, "Archived 1 item", components.ToastAction{Label: "Undo", PostURL: "/items/bulk"})

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "toast-container")
	assert.Contains(t, body, "Archived 1 item")
	assert.Contains(t, body, `hx-post="/items/bulk"`)
}

func TestWarningWithToast(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	response.WarningWithToast(w, r, "AI unavailable")

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "toast-container")
	assert.Contains(t, body, "AI unavailable")
}

func TestValidationErrors(t *testing.T) {
	t.Parallel()

	validate := validator.New()

	tests := []struct {
		name         string
		input        testInput
		wantContains string
	}{
		{
			name:         "required field",
			input:        testInput{Name: "", Category: "Tops"},
			wantContains: "required",
		},
		{
			name:         "min length",
			input:        testInput{Name: "A", Category: "Tops"},
			wantContains: "must be at least",
		},
		{
			name:         "max length",
			input:        testInput{Name: strings.Repeat("x", 11), Category: "Tops"},
			wantContains: "must be at most",
		},
		{
			name:         "oneof",
			input:        testInput{Name: "Shirt", Category: "Invalid"},
			wantContains: "must be one of",
		},
		{
			name:         "url validation",
			input:        testInput{Name: "Shirt", Category: "Tops", Email: "not-a-url"},
			wantContains: "valid URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validate.Struct(tt.input)
			require.Error(t, err)

			errs := err.(validator.ValidationErrors)
			msg := response.ValidationErrors(errs)
			assert.Contains(t, msg, tt.wantContains)
		})
	}
}
