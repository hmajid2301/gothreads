package handlers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *ItemBulkHandler) queuePhotoBackgrounds(w http.ResponseWriter, r *http.Request, ids []uuid.UUID) {
	result, err := h.service.QueueBulkPhotoBackgrounds(r.Context(), ids)
	if err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	message := fmt.Sprintf("%d queued, %d skipped", result.Queued, result.Skipped)
	if result.Failed > 0 {
		message = fmt.Sprintf("%s, %d couldn't be queued", message, result.Failed)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if result.Queued == 0 {
		response.WarningWithToast(w, r, message)
		return
	}
	w.Header().Set("HX-Trigger", bulkItemsDone)
	templ.Handler(pages.WardrobePhotoBackgroundStatus(pages.PhotoBackgroundStatusInput{Poll: true, Processing: true, OOB: true})).ServeHTTP(w, r)
	if result.Failed > 0 {
		response.WarningWithToast(w, r, message)
	} else {
		response.SuccessWithToast(w, r, message)
	}
}

func (h *ItemBulkHandler) PhotoBackgroundStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	batches, err := h.service.PhotoBackgroundBatches(r.Context())
	if err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	state := pages.PhotoBackgroundStatusInput{}
	var notice *service.PhotoBackgroundBatch
	for i := range batches {
		batch := &batches[i]
		state.Ready += len(batch.Photos)
		if batch.Pending > 0 {
			state.Processing, state.Poll = true, true
		} else if batch.HasNotice && notice == nil {
			notice = batch
		} else if batch.HasNotice {
			state.Poll = true
		}
	}
	if notice == nil {
		templ.Handler(pages.WardrobePhotoBackgroundStatus(state)).ServeHTTP(w, r)
		return
	}
	claimed, err := h.service.TakePhotoBackgroundNotice(r.Context(), notice.ID)
	if err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	if claimed {
		w.Header().Set("HX-Trigger", `{"photo-backgrounds-done":{"target":"body"}}`)
	}
	templ.Handler(pages.WardrobePhotoBackgroundStatus(state)).ServeHTTP(w, r)
	if !claimed {
		return
	}
	action := components.ToastAction{Label: "Review cut-outs", Href: "/wardrobe/backgrounds"}
	if notice.Failed == 0 && state.Ready > 0 {
		response.SuccessWithToastAction(w, r, "Background removal finished", action)
	} else if notice.Failed > 0 && state.Ready > 0 {
		message := fmt.Sprintf("Background removal finished · %d failed", notice.Failed)
		if err := components.ToastWithAction(message, components.ToastWarning, action).Render(r.Context(), w); err != nil {
			h.logger.ErrorContext(r.Context(), "failed to render background removal notice", "error", err)
		}
	} else if notice.Failed > 0 {
		response.WarningWithToast(w, r, fmt.Sprintf("Background removal finished · %d failed", notice.Failed))
	} else {
		response.SuccessWithToast(w, r, "Background removal finished")
	}
}

func (h *ItemBulkHandler) PhotoBackgroundReview(w http.ResponseWriter, r *http.Request) {
	h.renderPhotoBackgroundReview(w, r)
}

func (h *ItemBulkHandler) renderPhotoBackgroundReview(w http.ResponseWriter, r *http.Request) bool {
	batches, err := h.service.PhotoBackgroundBatches(r.Context())
	if err != nil {
		h.backgroundReviewError(w, r, err)
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("HX-Target") == "photo-background-review" {
		templ.Handler(pages.PhotoBackgroundReviewPanel(batches)).ServeHTTP(w, r)
	} else {
		templ.Handler(pages.PhotoBackgroundReviewPage(batches)).ServeHTTP(w, r)
	}
	return true
}

func (h *ItemBulkHandler) KeepBackgroundResult(w http.ResponseWriter, r *http.Request) {
	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo job ID")
		return
	}
	if err := h.service.KeepPhotoBackground(r.Context(), jobID); err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	if h.renderPhotoBackgroundReview(w, r) {
		response.SuccessWithToast(w, r, "Cut-out kept")
	}
}

func (h *ItemBulkHandler) UndoBackgroundResult(w http.ResponseWriter, r *http.Request) {
	in, ok := photoBackgroundJobIDs(w, r)
	if !ok {
		return
	}
	if err := h.service.UndoPhotoBackground(r.Context(), in); err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	if h.renderPhotoBackgroundReview(w, r) {
		response.SuccessWithToast(w, r, "Original restored")
	}
}

func (h *ItemBulkHandler) UndoBackgroundBatch(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("batchID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid background removal batch")
		return
	}
	n, err := h.service.UndoBulkPhotoBackgrounds(r.Context(), id)
	if err != nil {
		h.backgroundReviewError(w, r, err)
		return
	}
	if h.renderPhotoBackgroundReview(w, r) {
		response.SuccessWithToast(w, r, fmt.Sprintf("Restored %d original photos", n))
	}
}

func (h *ItemBulkHandler) backgroundReviewError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Photo result not found")
	case errors.Is(err, service.ErrInvalidBulkEdit):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
	case errors.Is(err, service.ErrPhotoBackgroundQueued):
		response.ErrorWithToast(w, r, http.StatusConflict, "Wait for this batch to finish before undoing all")
	default:
		h.logger.ErrorContext(r.Context(), "failed to update background review", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't update cut-outs")
	}
}
