package handlers

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-playground/validator/v10"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/views/pages"
)

const (
	maxShareFiles      = 10
	maxShareBodyBytes  = maxShareFiles*maxImageSize + 1<<20
	maxShareFieldBytes = 64 << 10
	maxShareTitleRunes = 500
	maxShareTextRunes  = 2000
)

// The OS share sheet navigates with Sec-Fetch-Site: none, which this allows;
// cross-site form posts are refused on top of the Lax session cookie.
var shareTargetOrigin = http.NewCrossOriginProtection()

var errShareTooManyFiles = errors.New("too many shared files")

type shareTargetRequest struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	URL   string `json:"url" validate:"max=2048"`
}

type sharedFile struct {
	name string
	data []byte
}

type sharePayload struct {
	req   shareTargetRequest
	files []sharedFile
}

func (h *ItemHandler) ShareTarget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := shareTargetOrigin.Check(r); err != nil {
		h.renderShareError(w, r, http.StatusForbidden, pages.ShareTargetErrorInput{Message: "That share came from another site."})
		return
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "multipart/form-data" {
		h.renderShareError(w, r, http.StatusUnsupportedMediaType, pages.ShareTargetErrorInput{Message: "That share wasn't photos or a link."})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.shareBodyLimit())
	payload, err := readSharePayload(r)
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			h.renderShareError(w, r, http.StatusRequestEntityTooLarge, pages.ShareTargetErrorInput{Message: "That's too much to share at once."})
		case errors.Is(err, errShareTooManyFiles):
			h.renderShareError(w, r, http.StatusBadRequest, pages.ShareTargetErrorInput{Message: fmt.Sprintf("Share up to %d photos at a time.", maxShareFiles)})
		default:
			h.logger.WarnContext(ctx, "failed to read share", slog.Any("error", err))
			h.renderShareError(w, r, http.StatusBadRequest, pages.ShareTargetErrorInput{Message: "We couldn't read what was shared."})
		}
		return
	}

	req := payload.req
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			h.renderShareError(w, r, http.StatusBadRequest, pages.ShareTargetErrorInput{Errs: errs})
			return
		}
		h.renderShareError(w, r, http.StatusBadRequest, pages.ShareTargetErrorInput{Message: "We couldn't read what was shared."})
		return
	}

	if len(payload.files) == 0 {
		h.redirectSharedLink(w, r, req)
		return
	}

	files := make([]service.UploadFileInput, 0, len(payload.files))
	for _, f := range payload.files {
		decoded, err := decodeImageBytes(f.name, f.data)
		if err != nil {
			var fileErr *imageFileError
			if !errors.As(err, &fileErr) {
				fileErr = &imageFileError{status: http.StatusBadRequest, message: unsupportedImageMessage, err: err}
			}
			h.logger.WarnContext(ctx, "failed to read shared photos", slog.Any("error", err))
			h.renderShareError(w, r, fileErr.status, pages.ShareTargetErrorInput{Message: fileErr.message})
			return
		}
		files = append(files, decoded)
	}

	if _, err := h.service.UploadAndAnalyzeMany(ctx, user.UserID, service.UploadAndAnalyzeManyInput{Files: files}); err != nil {
		h.logger.ErrorContext(ctx, "failed to queue shared photos", slog.Any("error", err))
		h.renderShareError(w, r, http.StatusInternalServerError, pages.ShareTargetErrorInput{Message: "Couldn't add those photos. Try again in a moment."})
		return
	}

	kind := flash.PhotosShared
	if req.URL != "" {
		kind = flash.PhotosSharedNoLink
	}
	if err := flash.Set(w, r, flash.Message{Kind: kind, N: len(files)}); err != nil {
		h.logger.WarnContext(ctx, "failed to set share flash", slog.Any("error", err))
	}
	http.Redirect(w, r, "/items/new?shared=1", http.StatusSeeOther)
}

func (h *ItemHandler) shareBodyLimit() int64 {
	if h.shareBodyBytes > 0 {
		return h.shareBodyBytes
	}
	return maxShareBodyBytes
}

// Streams the parts so an 11th photo is refused before anything is buffered
// to disk or decoded.
func readSharePayload(r *http.Request) (sharePayload, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return sharePayload{}, fmt.Errorf("failed to open share body: %w", err)
	}

	var payload sharePayload
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sharePayload{}, fmt.Errorf("failed to read share part: %w", err)
		}

		err = readSharePart(part, &payload)
		_ = part.Close()
		if err != nil {
			return sharePayload{}, err
		}
	}

	payload.req.Title = truncateRunes(strings.TrimSpace(payload.req.Title), maxShareTitleRunes)
	payload.req.Text = truncateRunes(strings.TrimSpace(payload.req.Text), maxShareTextRunes)
	payload.req.URL = strings.TrimSpace(payload.req.URL)
	return payload, nil
}

func readSharePart(part *multipart.Part, payload *sharePayload) error {
	if part.FormName() == "files" && part.FileName() != "" {
		if len(payload.files) == maxShareFiles {
			return errShareTooManyFiles
		}
		data, err := io.ReadAll(io.LimitReader(part, maxImageSize+1))
		if err != nil {
			return fmt.Errorf("failed to read shared file %q: %w", part.FileName(), err)
		}
		payload.files = append(payload.files, sharedFile{name: part.FileName(), data: data})
		return nil
	}

	var field *string
	switch part.FormName() {
	case "title":
		field = &payload.req.Title
	case "text":
		field = &payload.req.Text
	case "url":
		field = &payload.req.URL
	}
	if field == nil || *field != "" {
		if _, err := io.Copy(io.Discard, part); err != nil {
			return fmt.Errorf("failed to skip share field %q: %w", part.FormName(), err)
		}
		return nil
	}

	value, err := io.ReadAll(io.LimitReader(part, maxShareFieldBytes))
	if err != nil {
		return fmt.Errorf("failed to read share field %q: %w", part.FormName(), err)
	}
	*field = string(value)
	return nil
}

func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return strings.TrimSpace(string(runes[:n]))
}

func (h *ItemHandler) redirectSharedLink(w http.ResponseWriter, r *http.Request, req shareTargetRequest) {
	query := url.Values{}
	switch {
	case req.URL != "":
		query.Set("url", req.URL)
	case req.Text != "":
		query.Set("text", req.Text)
	default:
		h.renderShareError(w, r, http.StatusBadRequest, pages.ShareTargetErrorInput{Message: "Nothing to add: share photos or a shop link."})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/items/new?%s", query.Encode()), http.StatusSeeOther)
}

func (h *ItemHandler) renderShareError(w http.ResponseWriter, r *http.Request, status int, in pages.ShareTargetErrorInput) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := pages.ShareTargetError(in).Render(r.Context(), w); err != nil {
		h.logger.ErrorContext(r.Context(), "failed to render share error", slog.Any("error", err))
	}
}
