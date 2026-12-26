package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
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
