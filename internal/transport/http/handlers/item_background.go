package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *ItemHandler) QueuePhotoBackground(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	var photoID uuid.UUID
	if r.PathValue("photoID") != "cover" {
		photoID, err = uuid.FromString(r.PathValue("photoID"))
		if err != nil || photoID == uuid.Nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo ID")
			return
		}
	}
	var req struct {
		ImageURL string `json:"image_url" validate:"required,max=2048"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			response.ErrorFragmentWithToast(w, r, response.ErrorFragment{Status: http.StatusBadRequest, Message: "Invalid photo", View: components.FormErrors(invalid)})
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo")
		return
	}
	queued, err := h.service.QueuePhotoBackground(ctx, service.QueuePhotoBackgroundInput{ItemID: itemID, PhotoID: photoID, ExpectedURL: req.ImageURL})
	if err != nil {
		h.photoBackgroundError(w, r, err)
		return
	}
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		h.photoBackgroundError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	templ.Handler(pages.ItemGallery(pages.ItemGalleryInput{Item: item, Editable: true, Removal: queued})).ServeHTTP(w, r)
}

func (h *ItemHandler) PhotoBackgroundStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	in, ok := photoBackgroundJobIDs(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	job, err := h.service.GetPhotoBackgroundJob(ctx, in)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			w.WriteHeader(htmxStopPolling)
		} else {
			h.logger.ErrorContext(ctx, "failed to get photo background status", "error", err)
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	if job.Status.Active() && !job.NeedsOperator {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	item, err := h.service.GetItem(ctx, in.ItemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			w.WriteHeader(htmxStopPolling)
		} else {
			h.logger.ErrorContext(ctx, "failed to reload photo gallery", "error", err)
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	complete := job.Status == service.ItemUploadStatusCompleted && job.Photo != nil && job.Photo.PhotoURL != "" && !job.Photo.BackgroundKept
	parts := []templ.Component{
		pages.ItemGallery(pages.ItemGalleryInput{Item: item, Editable: true, Pending: h.photosPending(ctx, in.ItemID)}),
		pages.CarePhotoOptionsUpdate(item),
	}
	if atPhotoLimit(item) {
		parts = append(parts, pages.AddPhotosOOB(item))
	}
	if !complete {
		parts = append(parts, components.Toast("Couldn't remove the background. Your original is unchanged.", components.ToastError))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
	if complete {
		response.SuccessWithToastAction(w, r, "Background removed", components.ToastAction{
			Label: "Undo", PostURL: fmt.Sprintf("/items/%s/photos/background/%s/undo", in.ItemID, in.JobID),
		})
	}
}

func (h *ItemHandler) UndoPhotoBackground(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	in, ok := photoBackgroundJobIDs(w, r)
	if !ok {
		return
	}
	if err := h.service.UndoPhotoBackground(ctx, in); err != nil {
		h.photoBackgroundError(w, r, err)
		return
	}
	item, err := h.service.GetItem(ctx, in.ItemID)
	if err != nil {
		h.photoBackgroundError(w, r, err)
		return
	}
	parts := []templ.Component{
		pages.ItemGallery(pages.ItemGalleryInput{Item: item, Editable: true, OOB: true, Pending: h.photosPending(ctx, in.ItemID)}),
		pages.CarePhotoOptionsUpdate(item),
		components.Toast("Background restored", components.ToastSuccess),
	}
	if justBelowPhotoLimit(item) {
		parts = append(parts, pages.AddPhotosOOB(item))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *ItemHandler) pendingPhotoBackground(ctx context.Context, itemID uuid.UUID) service.QueuedPhotoBackground {
	pending, err := h.service.PendingPhotoBackground(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to find pending photo background removal", "error", err)
	}
	return pending
}

func (h *ItemHandler) photoBackgroundError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Photo not found")
	case errors.Is(err, service.ErrItemPhotoLimit):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "Make room for the cut-out by deleting an extra photo first")
	case errors.Is(err, service.ErrPhotoBackgroundUnavailable):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "This photo can't have its background removed")
	case errors.Is(err, service.ErrPhotoBackgroundQueued):
		response.ErrorWithToast(w, r, http.StatusConflict, "This photo is already being processed")
	default:
		h.logger.ErrorContext(r.Context(), "failed to update photo background", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't update the photo background")
	}
}

func photoBackgroundJobIDs(w http.ResponseWriter, r *http.Request) (service.PhotoBackgroundJobInput, bool) {
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return service.PhotoBackgroundJobInput{}, false
	}
	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo job ID")
		return service.PhotoBackgroundJobInput{}, false
	}
	return service.PhotoBackgroundJobInput{ItemID: itemID, JobID: jobID}, true
}
