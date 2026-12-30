package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
)

const maxUndoPieces = 50

type undoOutfitEditRequest struct {
	ItemIDs stringList `json:"item_ids" validate:"required,min=1,max=50,dive,uuid"`
}

func (h *OutfitHandler) WithValidator(validate *validator.Validate) *OutfitHandler {
	h.validate = validate
	return h
}

func (h *OutfitHandler) flashWornDays(w http.ResponseWriter, r *http.Request, edit service.OutfitEdit) {
	if len(edit.WornDays) == 0 || len(edit.PreviousItemIDs) == 0 || len(edit.PreviousItemIDs) > maxUndoPieces {
		return
	}
	m := flash.Message{Kind: flash.OutfitWornDaysUpdated, IDs: append([]uuid.UUID{edit.Outfit.ID}, edit.PreviousItemIDs...), N: len(edit.WornDays)}
	if len(edit.WornDays) == 1 {
		m.On = edit.WornDays[0].Format(time.DateOnly)
	}
	if err := flash.Set(w, r, m); err != nil {
		h.logger.WarnContext(r.Context(), "failed to set worn days flash", slog.Any("error", err))
	}
}

func (h *OutfitHandler) UndoOutfitEdit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	var req undoOutfitEditRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(invalid))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	ids := make([]uuid.UUID, len(req.ItemIDs))
	for i, raw := range req.ItemIDs {
		ids[i] = uuid.FromStringOrNil(raw)
	}

	synced, err := h.service.RestoreOutfitItems(ctx, service.RestoreOutfitItemsInput{OutfitID: outfitID, ItemIDs: ids})
	switch {
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "That outfit or one of its pieces is gone")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to undo outfit edit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to undo")
		return
	}

	if err := flash.Set(w, r, flash.Message{Kind: flash.OutfitEditUndone, N: len(synced.Days)}); err != nil {
		h.logger.WarnContext(ctx, "failed to set undo flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Refresh", "true")
}
