package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *ItemHandler) AddPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	files, err := h.readImageFiles(w, r)
	if err != nil {
		return
	}

	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		h.photoUploadError(w, r, err)
		return
	}
	pending, err := h.service.CountPendingItemPhotos(ctx, user.UserID, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to count pending item photos", slog.Any("error", err))
	}
	if room := service.PhotoRoom(item, pending); len(files) > room {
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, photoRoomMessage(room))
		return
	}

	keep := keepBackground(r)
	queued := 0
	var firstErr error
	for _, file := range files {
		if _, err := h.service.AddItemPhoto(ctx, service.AddItemPhotoInput{
			UserID: user.UserID, ItemID: itemID, Filename: file.Filename, ImageData: file.ImageData, KeepBackground: keep,
		}); err != nil {
			h.logger.WarnContext(ctx, "failed to queue item photo", slog.String("filename", file.Filename), slog.Any("error", err))
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		queued++
	}
	if queued == 0 {
		h.photoUploadError(w, r, firstErr)
		return
	}

	gallery := pages.ItemGalleryInput{Item: item, Editable: true, Pending: true}
	if pending > 0 {
		gallery.Removal = h.pendingPhotoBackground(ctx, itemID)
	}
	parts := []templ.Component{pages.ItemGallery(gallery)}
	uploads, err := h.service.ListRecentItemUploads(ctx, user.UserID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list uploads after queueing item photos", slog.Any("error", err))
	} else {
		parts = append(parts, components.ItemUploadQueuePanelOOB(uploads))
	}
	switch {
	case queued < len(files):
		parts = append(parts, components.Toast(photosPartlyQueuedMessage(queued, len(files)), components.ToastWarning))
	case err != nil:
		parts = append(parts, components.Toast(photosQueuedMessage(len(files)), components.ToastSuccess))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *ItemHandler) photoUploadError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
	case errors.Is(err, service.ErrItemPhotoLimit):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "This item already has the maximum number of photos")
	default:
		h.logger.ErrorContext(r.Context(), "failed to add item photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
	}
}

func photoRoomMessage(room int) string {
	switch {
	case room <= 0:
		return "This item already has the maximum number of photos"
	case room == 1:
		return "You can add 1 more photo to this item"
	default:
		return fmt.Sprintf("You can add %d more photos to this item", room)
	}
}

func photosPartlyQueuedMessage(queued, total int) string {
	failed := total - queued
	if failed == 1 {
		return fmt.Sprintf("Added %d of %d photos; 1 couldn't be added", queued, total)
	}
	return fmt.Sprintf("Added %d of %d photos; %d couldn't be added", queued, total, failed)
}

func photosQueuedMessage(n int) string {
	if n == 1 {
		return "Adding 1 photo"
	}
	return fmt.Sprintf("Adding %d photos", n)
}

const htmxStopPolling = 286

func (h *ItemHandler) Photos(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		w.Header().Set("HX-Reswap", "none")
		if errors.Is(err, service.ErrItemNotFound) {
			w.WriteHeader(htmxStopPolling)
			return
		}
		h.logger.ErrorContext(ctx, "failed to reload item photos", slog.Any("error", err))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	pending, err := h.service.CountPendingItemPhotos(ctx, user.UserID, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to count pending item photos", slog.Any("error", err))
	}
	gallery := pages.ItemGalleryInput{Item: item, Editable: true, Pending: pending > 0}
	if pending > 0 {
		gallery.Removal = h.pendingPhotoBackground(ctx, itemID)
		have, _ := strconv.Atoi(r.URL.Query().Get("have"))
		if gallery.Removal.JobID == uuid.Nil && have == pages.GalleryCount(item) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	parts := []templ.Component{
		pages.ItemGallery(gallery),
		pages.CarePhotoOptionsUpdate(item),
	}
	if atPhotoLimit(item) {
		parts = append(parts, pages.AddPhotosOOB(item))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *ItemHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, photoID, ok := itemPhotoIDs(w, r)
	if !ok {
		return
	}

	if err := h.service.DeleteItemPhoto(ctx, itemID, photoID); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Photo not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete item photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete photo")
		return
	}

	h.renderItemGallery(ctx, w, r, itemGalleryUpdate{itemID: itemID, toast: "Photo removed", refreshAddPhotos: justBelowPhotoLimit})
}

func (h *ItemHandler) SetPhotoAsCover(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, photoID, ok := itemPhotoIDs(w, r)
	if !ok {
		return
	}

	if err := h.service.SetItemPhotoAsCover(ctx, itemID, photoID); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Photo not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set item cover photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to set cover photo")
		return
	}

	h.renderItemGallery(ctx, w, r, itemGalleryUpdate{itemID: itemID, toast: "Cover photo updated", refreshAddPhotos: justBelowPhotoLimit})
}

type itemGalleryUpdate struct {
	itemID uuid.UUID
	toast  string
	// The add-photos block only changes when the item crosses the photo limit; re-rendering it otherwise would reset
	// an upload the user is choosing.
	refreshAddPhotos func(service.Item) bool
}

func (h *ItemHandler) renderItemGallery(ctx context.Context, w http.ResponseWriter, r *http.Request, update itemGalleryUpdate) {
	item, err := h.service.GetItem(ctx, update.itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload item photos", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload item")
		return
	}
	parts := []templ.Component{
		pages.ItemGallery(pages.ItemGalleryInput{Item: item, Editable: true, Pending: h.photosPending(ctx, update.itemID)}),
		pages.CarePhotoOptionsUpdate(item),
	}
	if update.refreshAddPhotos != nil && update.refreshAddPhotos(item) {
		parts = append(parts, pages.AddPhotosOOB(item))
	}
	parts = append(parts, components.Toast(update.toast, components.ToastSuccess))
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *ItemHandler) photosPending(ctx context.Context, itemID uuid.UUID) bool {
	user := auth.MustGetFromContext(ctx)
	pending, err := h.service.CountPendingItemPhotos(ctx, user.UserID, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to count pending item photos", slog.Any("error", err))
		return false
	}
	return pending > 0
}

func atPhotoLimit(item service.Item) bool {
	return len(item.Photos) >= service.MaxItemPhotos
}

func justBelowPhotoLimit(item service.Item) bool {
	return len(item.Photos) == service.MaxItemPhotos-1
}

func itemPhotoIDs(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return uuid.Nil, uuid.Nil, false
	}
	photoID, err := uuid.FromString(r.PathValue("photoID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo ID")
		return uuid.Nil, uuid.Nil, false
	}
	return itemID, photoID, true
}
