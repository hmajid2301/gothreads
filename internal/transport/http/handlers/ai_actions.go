package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

func aiActionOff(w http.ResponseWriter, r *http.Request) bool {
	if !config.AIOff(r.Context()) {
		return false
	}
	response.ErrorWithToast(w, r, http.StatusServiceUnavailable, "Set up AI in Settings before running this check.")
	return true
}

type CancelAIInput struct {
	Dismiss func(context.Context, service.DismissAIJobInput) error
	Kind    string
	Next    http.HandlerFunc
}

func CancelAI(in CancelAIInput) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, jobID := uuid.FromStringOrNil(r.PathValue("id")), uuid.FromStringOrNil(r.PathValue("jobID"))
		if id == uuid.Nil || jobID == uuid.Nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid AI check")
			return
		}
		err := in.Dismiss(r.Context(), service.DismissAIJobInput{ID: jobID, UserID: auth.MustGetFromContext(r.Context()).UserID, ResourceID: id, Kind: in.Kind})
		if errors.Is(err, service.ErrNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "AI check not found")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to dismiss AI check", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t cancel the AI check. Try again.")
			return
		}
		if in.Kind == service.ItemFitJobKind {
			w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/fit/photos", id))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		in.Next(w, r)
	}
}

const outfitSuggestStarted = "outfit-suggest-started"

func suggestionStarted(w http.ResponseWriter, r *http.Request, jobID uuid.UUID) {
	trigger, err := json.Marshal(map[string]map[string]string{outfitSuggestStarted: {"id": jobID.String()}})
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to encode suggestion trigger", slog.Any("error", err))
	} else {
		w.Header().Set("HX-Trigger", string(trigger))
	}
	response.SuccessWithToast(w, r, "Outfit suggestion started")
}

type CancelSuggestionInput struct {
	Dismiss  func(context.Context, service.DismissAIJobInput) error
	Validate *validator.Validate
}

func CancelSuggestion(in CancelSuggestionInput) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		form := struct {
			JobID string `json:"job_id" validate:"required,uuid"`
		}{JobID: r.PostForm.Get("job_id")}
		if err := in.Validate.Struct(form); err != nil {
			var invalid validator.ValidationErrors
			if !errors.As(err, &invalid) {
				response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
				return
			}
			w.Header().Set("HX-Retarget", "#outfit-suggestion-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		err := in.Dismiss(r.Context(), service.DismissAIJobInput{
			ID: uuid.FromStringOrNil(form.JobID), UserID: auth.MustGetFromContext(r.Context()).UserID, Kind: service.OutfitSuggestJobKind,
		})
		if errors.Is(err, service.ErrNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "AI suggestion not found")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "failed to cancel AI suggestion", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t cancel the AI suggestion. Try again.")
			return
		}
		response.SuccessWithToast(w, r, "AI suggestion cancelled")
	}
}
