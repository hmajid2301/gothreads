package response

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"gothreads/internal/transport/http/views/components"
)

func ErrorWithToast(w http.ResponseWriter, r *http.Request, statusCode int, message string) {
	w.Header().Set("HX-Reswap", "none")
	w.WriteHeader(statusCode)
	if err := components.Toast(message, components.ToastError).Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "failed to render error toast", slog.Any("error", err))
	}
}

func SuccessWithToast(w http.ResponseWriter, r *http.Request, message string) {
	if err := components.Toast(message, components.ToastSuccess).Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "failed to render success toast", slog.Any("error", err))
	}
}

func SuccessWithToastAction(w http.ResponseWriter, r *http.Request, message string, action components.ToastAction) {
	if err := components.ToastWithAction(message, components.ToastSuccess, action).Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "failed to render success toast", slog.Any("error", err))
	}
}

func WarningWithToast(w http.ResponseWriter, r *http.Request, message string) {
	if err := components.Toast(message, components.ToastWarning).Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "failed to render warning toast", slog.Any("error", err))
	}
}

func ValidationErrors(errs validator.ValidationErrors) string {
	for _, e := range errs {
		switch e.Tag() {
		case "required", "required_if", "required_without":
			return fmt.Sprintf("%s is required", e.Field())
		case "min":
			return fmt.Sprintf("%s must be at least %s characters", e.Field(), e.Param())
		case "max":
			return fmt.Sprintf("%s must be at most %s characters", e.Field(), e.Param())
		case "oneof":
			return fmt.Sprintf("%s must be one of: %s", e.Field(), e.Param())
		case "url", "http_url":
			return fmt.Sprintf("%s must be a valid URL", e.Field())
		case "required_with":
			return fmt.Sprintf("%s is required with %s", e.Field(), e.Param())
		case "iso4217":
			return fmt.Sprintf("%s must be a currency code like GBP", e.Field())
		}
	}

	return "Validation failed"
}
