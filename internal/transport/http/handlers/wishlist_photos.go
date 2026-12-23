package handlers

import (
	"bytes"
	"errors"
	"image"
	"io"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func (h *WishlistHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	key, err := wishlistPhotoScope(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	if !parseWishlistMultipart(w, r) {
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	image, ok := readWishlistPhoto(w, r)
	if !ok {
		return
	}
	if image == nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Choose a photo first.")
		return
	}
	_, err = h.store.AddWantPhoto(r.Context(), service.AddWantPhotoInput{WantID: key.WantID, LinkID: key.LinkID, Image: *image})
	h.updated(w, r, key.WantID, err)
}

func (h *WishlistHandler) Photo(w http.ResponseWriter, r *http.Request) {
	key, err := wishlistPhotoKey(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	img, err := h.store.GetWantPhoto(r.Context(), key)
	h.writeWishlistImage(w, r, img, err)
}

func (h *WishlistHandler) RemovePhoto(w http.ResponseWriter, r *http.Request) {
	key, err := wishlistPhotoKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") != "true" && r.PostFormValue("confirm") != "yes" {
		templ.Handler(pages.WishlistPhotoRemoveConfirm(r.URL.Path, wishlistDetailPath(key.WantID))).ServeHTTP(w, r)
		return
	}
	h.updated(w, r, key.WantID, h.store.RemoveWantPhoto(r.Context(), key))
}

func wishlistPhotoScope(r *http.Request) (service.WantPhotoKey, error) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		return service.WantPhotoKey{}, service.ErrNotFound
	}
	key := service.WantPhotoKey{WantID: id}
	if link := r.PathValue("linkID"); link != "" {
		id, err := uuid.FromString(link)
		if err != nil {
			return service.WantPhotoKey{}, service.ErrNotFound
		}
		key.LinkID = &id
	}
	return key, nil
}

func wishlistPhotoKey(r *http.Request) (service.WantPhotoKey, error) {
	key, err := wishlistPhotoScope(r)
	if err != nil {
		return key, err
	}
	key.PhotoID, err = uuid.FromString(r.PathValue("photoID"))
	if err != nil {
		return service.WantPhotoKey{}, service.ErrNotFound
	}
	return key, nil
}

func parseWishlistMultipart(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxImageSize+(32<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			wishlistFormError(w, r, http.StatusRequestEntityTooLarge, "Photo is too large (maximum 15 MiB).")
		} else {
			wishlistFormError(w, r, http.StatusBadRequest, "Couldn’t read the photo form.")
		}
		return false
	}
	return true
}

func readWishlistPhoto(w http.ResponseWriter, r *http.Request) (*service.WantLinkImage, bool) {
	files := r.MultipartForm.File["image"]
	if len(files) == 0 {
		return nil, true
	}
	if len(files) != 1 {
		wishlistFormError(w, r, http.StatusBadRequest, "Upload one photo at a time.")
		return nil, false
	}
	file, err := files[0].Open()
	if err != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Couldn’t open the photo.")
		return nil, false
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxImageSize+1))
	if err != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Couldn’t read the photo.")
		return nil, false
	}
	if len(data) > maxImageSize {
		wishlistFormError(w, r, http.StatusRequestEntityTooLarge, "Photo is too large (maximum 15 MiB).")
		return nil, false
	}
	data, err = normalizeImage(data)
	if err != nil || validateImageDimensions(data) != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Choose a valid JPG, PNG or WebP under 20 megapixels.")
		return nil, false
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Couldn’t decode the photo. Choose another JPG, PNG or WebP.")
		return nil, false
	}
	return &service.WantLinkImage{Data: data, ContentType: http.DetectContentType(data)}, true
}
