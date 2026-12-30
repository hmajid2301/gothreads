package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

const draftListLimit = 50

type draftOutfitRequest struct {
	Name        string   `json:"name" validate:"max=255"`
	Description string   `json:"description" validate:"max=1000"`
	Tags        []string `json:"tags" validate:"max=8,dive,max=24"`
	Seasons     []string `json:"seasons" validate:"max=4,dive,oneof=spring summer autumn winter"`
	ItemIDs     []string `json:"item_ids" validate:"dive,required,uuid"`
}

func (h *OutfitHandler) decodeDraftRequest(w http.ResponseWriter, r *http.Request) (service.CreateOutfitInput, bool) {
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}
	req := draftOutfitRequest{
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Description: r.PostFormValue("description"),
		Tags:        formTags(r.PostForm["tags"]),
		Seasons:     r.PostForm["seasons"],
		ItemIDs:     nonEmpty(r.PostForm["item_ids"]),
	}
	if err := h.validate.Struct(req); err != nil {
		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(validationErrs))
			return service.CreateOutfitInput{}, false
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}
	itemIDs := make([]uuid.UUID, len(req.ItemIDs))
	for i, id := range req.ItemIDs {
		itemIDs[i] = uuid.FromStringOrNil(id)
	}
	return service.CreateOutfitInput{Name: req.Name, Description: req.Description, Tags: req.Tags, Seasons: req.Seasons, ItemIDs: itemIDs}, true
}

func (h *OutfitHandler) CreateDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	input, ok := h.decodeDraftRequest(w, r)
	if !ok {
		return
	}

	outfit, err := h.service.CreateDraft(ctx, user.UserID, input)
	if err != nil {
		h.draftError(w, r, err, "failed to create outfit draft")
		return
	}

	// The calendar modal keeps the calendar URL; pushing the edit page there would leave the user on it after saving.
	if r.PostFormValue(calendarViewField) == "" {
		pushURL := fmt.Sprintf("/outfits/%s/edit", outfit.ID.String())
		if day, ok := parsePlanDay(r.PostFormValue(plannedOnField)); ok {
			pushURL = fmt.Sprintf("%s?date=%s", pushURL, day.Format(time.DateOnly))
		}
		w.Header().Set("HX-Push-Url", pushURL)
	}
	templ.Handler(pages.DraftCreated(outfit.ID.String())).ServeHTTP(w, r)
}

func (h *OutfitHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	input, ok := h.decodeDraftRequest(w, r)
	if !ok {
		return
	}

	_, err := h.service.SaveDraft(ctx, outfitID, input)
	// An autosave still in flight when the outfit was published; the publish already carried the form.
	if errors.Is(err, service.ErrOutfitNotDraft) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		h.draftError(w, r, err, "failed to save outfit draft")
		return
	}

	templ.Handler(pages.DraftStatus("Saved", true)).ServeHTTP(w, r)
}

func (h *OutfitHandler) PublishDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	input, ok := h.decodeOutfitRequest(w, r)
	if !ok {
		return
	}

	input.AllowDuplicate = r.PostFormValue("allow_duplicate") == "true"
	outfit, err := h.service.PublishDraft(ctx, outfitID, input)
	if err != nil {
		h.draftError(w, r, err, "failed to publish outfit draft")
		return
	}

	h.finishCreate(w, r, outfit)
}

func (h *OutfitHandler) DeleteDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}

	if err := h.service.DeleteDraft(ctx, outfitID); err != nil {
		h.draftError(w, r, err, "failed to delete outfit draft")
		return
	}

	response.SuccessWithToast(w, r, "Draft deleted")
}

func (h *OutfitHandler) showDrafts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	drafts, err := h.service.ListDraftOutfits(ctx, draftListLimit)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfit drafts", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.OutfitDrafts(drafts, h.currentSeason(ctx))).ServeHTTP(w, r)
}

func (h *OutfitHandler) draftError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, service.ErrOutfitNotDraft):
		response.ErrorWithToast(w, r, http.StatusConflict, "This outfit is already saved")
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
	case errors.Is(err, service.ErrInvalidOutfit):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit data")
	default:
		h.logger.ErrorContext(r.Context(), msg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
	}
}

func pathOutfitID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return uuid.Nil, false
	}
	return id, true
}
