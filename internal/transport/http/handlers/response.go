package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-playground/validator/v10"
)

func ErrorWithToast(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "text/html")
	w.Header().Set("HX-Trigger", fmt.Sprintf(`{"add-toast": {"message": %q, "type": "error"}}`, message))
	w.WriteHeader(statusCode)
	_, _ = fmt.Fprintf(w, `<div class="p-4 rounded-xl border border-red-200 bg-red-50 text-red-700 text-sm">%s</div>`, message)
}

func SuccessWithToast(w http.ResponseWriter, message string) {
	w.Header().Set("HX-Trigger", fmt.Sprintf(`{"add-toast": {"message": %q, "type": "success"}}`, message))
}

func JSONError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func ValidationErrors(errs validator.ValidationErrors) string {
	for _, e := range errs {
		switch e.Tag() {
		case "required":
			return fmt.Sprintf("%s is required", e.Field())
		case "min":
			return fmt.Sprintf("%s must be at least %s characters", e.Field(), e.Param())
		case "max":
			return fmt.Sprintf("%s must be at most %s characters", e.Field(), e.Param())
		case "oneof":
			return fmt.Sprintf("%s must be one of: %s", e.Field(), e.Param())
		case "url":
			return fmt.Sprintf("%s must be a valid URL", e.Field())
		}
	}

	return "Validation failed"
}
