package handlers

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *ItemHandler) UploadAndAnalyze(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	files, err := h.readImageFiles(w, r)
	if err != nil {
		return
	}

	_, err = h.service.UploadAndAnalyzeMany(ctx, user.UserID, service.UploadAndAnalyzeManyInput{
		Files:          files,
		KeepBackground: keepBackground(r),
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to queue upload batch", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Upload failed")
		return
	}

	uploads, err := h.service.ListRecentItemUploads(ctx, user.UserID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list uploads after queueing batch", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Upload queued, but refresh failed")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.ItemUploadQueuePanelOOB(uploads).Render(ctx, w)
	_ = components.ItemUploadQueueCardOOB(uploads).Render(ctx, w)
	_ = components.Toast("Uploads queued for analysis", components.ToastSuccess).Render(ctx, w)
	_ = components.UploadQueuedSignal().Render(ctx, w)
}

func (h *ItemHandler) RetryUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid upload ID")
		return
	}

	upload, err := h.service.RetryUpload(ctx, service.RetryUploadInput{UserID: user.UserID, JobID: jobID})
	h.renderUploadRetry(w, r, uploadRetryResult{jobID: jobID, upload: upload, err: err})
}

func (h *ItemHandler) ReuploadPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid upload ID")
		return
	}
	files, err := h.readImageFiles(w, r)
	if err != nil {
		return
	}
	if len(files) != 1 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose one photo")
		return
	}

	upload, err := h.service.ReuploadPhoto(ctx, service.ReuploadPhotoInput{UserID: user.UserID, JobID: jobID, File: files[0]})
	h.renderUploadRetry(w, r, uploadRetryResult{jobID: jobID, upload: upload, err: err})
}

type uploadRetryResult struct {
	jobID  uuid.UUID
	upload service.ItemUpload
	err    error
}

func (h *ItemHandler) renderUploadRetry(w http.ResponseWriter, r *http.Request, result uploadRetryResult) {
	ctx := r.Context()
	switch {
	case errors.Is(result.err, service.ErrUploadPhotoGone):
		response.ErrorWithToast(w, r, http.StatusConflict, "That photo is no longer kept. Upload it again.")
		return
	case errors.Is(result.err, service.ErrUploadNotRetryable):
		response.ErrorWithToast(w, r, http.StatusConflict, "That upload can't be retried")
		return
	case errors.Is(result.err, service.ErrNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Upload not found")
		return
	case result.err != nil:
		h.logger.ErrorContext(ctx, "failed to retry photo upload", "job_id", result.jobID, "error", result.err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't retry that photo. Try again later.")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.ItemUploadQueuePanelOOB([]service.ItemUpload{result.upload}).Render(ctx, w)
	_ = components.ItemUploadQueueCardOOB([]service.ItemUpload{result.upload}).Render(ctx, w)
}

func (h *ItemHandler) ReplaceImage(w http.ResponseWriter, r *http.Request) {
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
	if len(files) != 1 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose one photo")
		return
	}

	item, err := h.service.ReplaceItemImage(ctx, user.UserID, itemID, files[0].ImageData)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to replace item image", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to replace photo")
		return
	}

	templ.Handler(templ.Join(
		pages.ItemPhoto(item, true),
		components.Toast("Photo replaced", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *ItemHandler) ListUploads(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	uploads, err := h.service.ListRecentItemUploads(ctx, user.UserID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item uploads", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load uploads")
		return
	}

	var ratings []service.OutfitRatingActivity
	if h.ratings != nil {
		ratings, err = h.ratings.ListRecentOutfitRatingActivity(ctx, user.UserID, 20)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list rating activity", "error", err)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	templ.Handler(components.BackgroundActivityDock(uploads, ratings)).ServeHTTP(w, r)
}

func (h *ItemHandler) ListUploadQueue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	uploads, err := h.service.ListRecentItemUploads(ctx, user.UserID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item uploads", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load uploads")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	templ.Handler(components.ItemUploadQueueCard(uploads)).ServeHTTP(w, r)
}

func (h *ItemHandler) readImageFiles(w http.ResponseWriter, r *http.Request) ([]service.UploadFileInput, error) {
	return readImageFiles(w, r)
}

func readImageFiles(w http.ResponseWriter, r *http.Request) ([]service.UploadFileInput, error) {
	if err := parseMultipartForm(r); err != nil {
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File too large")
		return nil, err
	}

	fileHeaders := r.MultipartForm.File["image"]
	if len(fileHeaders) == 0 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "No image provided")
		return nil, fmt.Errorf("failed to read upload files: no image provided")
	}

	files, err := decodeImageFiles(fileHeaders)
	if err != nil {
		var fileErr *imageFileError
		if errors.As(err, &fileErr) {
			response.ErrorWithToast(w, r, fileErr.status, fileErr.message)
		}
		return nil, err
	}
	return files, nil
}

type imageFileError struct {
	status  int
	message string
	err     error
}

func (e *imageFileError) Error() string { return e.err.Error() }

func (e *imageFileError) Unwrap() error { return e.err }

func decodeImageFiles(fileHeaders []*multipart.FileHeader) ([]service.UploadFileInput, error) {
	files := make([]service.UploadFileInput, 0, len(fileHeaders))
	for _, fileHeader := range fileHeaders {
		file, err := fileHeader.Open()
		if err != nil {
			return nil, &imageFileError{status: http.StatusBadRequest, message: "Failed to open file", err: fmt.Errorf("failed to open upload file %q: %w", fileHeader.Filename, err)}
		}

		imageBytes, readErr := io.ReadAll(io.LimitReader(file, maxImageSize+1))
		_ = file.Close()
		if readErr != nil {
			return nil, &imageFileError{status: http.StatusInternalServerError, message: "Failed to read file", err: fmt.Errorf("failed to read upload file %q: %w", fileHeader.Filename, readErr)}
		}

		decoded, err := decodeImageBytes(fileHeader.Filename, imageBytes)
		if err != nil {
			return nil, err
		}
		files = append(files, decoded)
	}

	return files, nil
}

func decodeImageBytes(filename string, imageBytes []byte) (service.UploadFileInput, error) {
	if len(imageBytes) > maxImageSize {
		return service.UploadFileInput{}, &imageFileError{status: http.StatusRequestEntityTooLarge, message: "File larger than 15MB", err: fmt.Errorf("failed to validate upload file %q: file is too large", filename)}
	}
	imageBytes, err := normalizeImage(imageBytes)
	if err != nil {
		return service.UploadFileInput{}, &imageFileError{status: http.StatusBadRequest, message: unsupportedImageMessage, err: fmt.Errorf("failed to validate upload file %q type: %w", filename, err)}
	}
	if err := validateImageDimensions(imageBytes); err != nil {
		return service.UploadFileInput{}, &imageFileError{status: http.StatusBadRequest, message: err.Error(), err: fmt.Errorf("failed to validate upload file %q dimensions: %w", filename, err)}
	}
	return service.UploadFileInput{Filename: filename, ImageData: imageBytes}, nil
}

func keepBackground(r *http.Request) bool {
	return r.FormValue("remove_background") != "1"
}
