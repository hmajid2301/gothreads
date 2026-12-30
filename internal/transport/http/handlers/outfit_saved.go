package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type saveOutfitRequest struct {
	Name  string `json:"name" validate:"required,max=255"`
	Today string `json:"today"`
}

func decodeSaveOutfit(w http.ResponseWriter, r *http.Request, validate *validator.Validate) (saveOutfitRequest, bool) {
	var req saveOutfitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return req, false
	}
	req.Name = strings.TrimSpace(req.Name)
	if err := validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return req, false
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.SaveOutfitErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return req, false
	}
	return req, true
}

func (h *OutfitHandler) SaveOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid outfit ID")
	if !ok {
		return
	}
	req, ok := decodeSaveOutfit(w, r, h.validate)
	if !ok {
		return
	}

	_, err := h.service.SaveOutfit(ctx, service.SaveOutfitInput{ID: id, Name: req.Name})
	if errors.Is(err, service.ErrOutfitNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to save outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	if err := flash.Set(w, r, flash.Message{Kind: flash.OutfitSaved}); err != nil {
		h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Redirect", fmt.Sprintf("/outfits/%s", id))
}

func (h *OutfitHandler) RemoveFromSaved(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid outfit ID")
	if !ok {
		return
	}

	_, err := h.service.RemoveFromSaved(ctx, id)
	switch {
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		return
	case errors.Is(err, service.ErrOutfitNeverWorn):
		response.ErrorWithToast(w, r, http.StatusConflict, "You haven't worn this outfit, so delete it instead")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to remove outfit from saved", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to remove outfit from saved")
		return
	}
	if err := flash.Set(w, r, flash.Message{Kind: flash.OutfitUnsaved}); err != nil {
		h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Redirect", fmt.Sprintf("/outfits/%s", id))
}

func (h *CalendarHandler) SaveEntryOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}
	req, ok := decodeSaveOutfit(w, r, h.validate)
	if !ok {
		return
	}

	entries, err := h.calendar.GetEntries(ctx, ref.Day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load calendar entries", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	var entry *service.OutfitDay
	for i := range entries {
		if entries[i].ID == ref.ID {
			entry = &entries[i]
		}
	}
	if entry == nil {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	_, err = h.outfits.SaveOutfit(ctx, service.SaveOutfitInput{ID: entry.OutfitID, Name: req.Name})
	if errors.Is(err, service.ErrOutfitNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to save the day's outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(ctx, req.Today), toast: "Saved to Outfits"})
}

func (h *OutfitHandler) showWorn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	worn, err := h.service.ListWornOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list worn outfits", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.WornOutfits(pages.WornOutfitsInput{Outfits: worn})).ServeHTTP(w, r)
}
